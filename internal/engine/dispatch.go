// Package engine switches verified, separately released extension processes.
// A native engine is trusted with the same product privileges as a core binary.
// No executable or address is accepted directly from an HTTP request.
package engine

import (
	"broka/internal/catalog"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type process struct {
	digest    string
	proxy     *httputil.ReverseProxy
	cmd       *exec.Cmd
	dead      chan struct{}
	transport *http.Transport
}
type dispatch struct {
	sync.Mutex
	ctx                       context.Context
	db                        *pgxpool.Pool
	name, table, base, prefix string
	core                      http.Handler
	current                   *process
	retry                     string
	retryAt                   time.Time
}

func Attach(ctx context.Context, db *pgxpool.Pool, name, base string, core http.Handler) http.Handler {
	u, _ := url.Parse(base)
	d := &dispatch{ctx: ctx, db: db, name: name, base: base, table: "package_engine", core: core, prefix: u.Path}
	if name == "blog" {
		d.table = "blog_package_engine"
	}
	go func() {
		ticker := time.NewTicker(4 * time.Second)
		defer ticker.Stop()
		for {
			_, _ = d.resolve(ctx)
			select {
			case <-ctx.Done():
				d.Lock()
				old := d.current
				d.current = nil
				d.Unlock()
				if old != nil {
					old.stop()
				}
				return
			case <-ticker.C:
			}
		}
	}()
	return d
}
func (d *dispatch) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, d.prefix)
	if path == "/healthz" || strings.HasPrefix(path, "/static/") || path == "/extensions" || r.Method == "GET" && path == "/admin" && r.URL.Query().Get("section") == "extensions" {
		d.core.ServeHTTP(w, r)
		return
	}
	p, err := d.resolve(r.Context())
	if err != nil {
		w.Header().Set("Retry-After", "5")
		http.Error(w, "Extension service unavailable", 503)
		return
	}
	if p == nil {
		d.core.ServeHTTP(w, r)
		return
	}
	p.proxy.ServeHTTP(w, r)
}
func (d *dispatch) resolve(ctx context.Context) (*process, error) {
	var digest string
	e := d.db.QueryRow(ctx, "SELECT digest FROM "+d.table).Scan(&digest)
	if e != nil && !errors.Is(e, pgx.ErrNoRows) {
		return nil, e
	}
	d.Lock()
	defer d.Unlock()
	if d.ctx.Err() != nil {
		return nil, d.ctx.Err()
	}
	prev := d.current
	if prev != nil && prev.digest == digest {
		select {
		case <-prev.dead:
		default:
			return prev, nil
		}
	}
	if digest != "" && digest == d.retry && time.Now().Before(d.retryAt) {
		return nil, errors.New("cooldown")
	}
	// Recheck the requested version under the lock to reject stale lookups.
	if digest == "" {
		if prev != nil {
			var active bool
			if err := d.db.QueryRow(ctx, "SELECT EXISTS(SELECT FROM "+d.table+")").Scan(&active); err != nil || active {
				return nil, errors.New("stale epoch")
			}
			d.current = nil
			go prev.stop()
		}
		return nil, nil
	}
	p, e := d.launch(digest)
	if e != nil {
		d.retry = digest
		d.retryAt = time.Now().Add(8 * time.Second)
		slog.Error("extension service rejected", "product", d.name, "error", e)
		return nil, e
	}
	d.retry = ""
	d.current = p
	if prev != nil {
		go prev.stop()
	}
	return p, nil
}
func (p *process) stop() {
	p.transport.CloseIdleConnections()
	_ = p.cmd.Process.Signal(syscall.SIGTERM)
	select {
	case <-p.dead:
	case <-time.After(17 * time.Second):
		_ = p.cmd.Process.Kill()
	}
}
func (d *dispatch) launch(digest string) (*process, error) {
	ctx, cancel := context.WithTimeout(d.ctx, 30*time.Second)
	defer cancel()
	var raw, proof []byte
	var version int64
	if err := d.db.QueryRow(ctx, "SELECT version,proof,artifact FROM "+d.table+" WHERE digest=$1", digest).Scan(&version, &proof, &raw); err != nil {
		return nil, err
	}
	idx, err := catalog.Decode(proof, catalog.Key())
	item, ok := idx.Find(d.name + "-engine")
	if err != nil || !ok || idx.Version != version || item.Kind != "runtime" || item.SHA256 != digest || int64(len(raw)) != item.Bytes || fmt.Sprintf("%x", sha256.Sum256(raw)) != digest {
		return nil, errors.New("unverified engine")
	}
	dir, err := os.MkdirTemp(os.Getenv("BROKA_ENGINE_DIR"), "broka-")
	if err != nil {
		return nil, err
	}
	cleanup := true
	defer func() {
		if cleanup {
			os.RemoveAll(dir)
		}
	}()
	path := filepath.Join(dir, "service")
	if err = os.WriteFile(path, raw, 0700); err != nil {
		return nil, err
	}
	sock := filepath.Join(dir, "http.sock")
	l, e := net.ListenUnix("unix", &net.UnixAddr{Name: sock, Net: "unix"})
	if e != nil {
		return nil, e
	}
	l.SetUnlinkOnClose(false)
	defer l.Close()
	fd, e := l.File()
	if e != nil {
		return nil, e
	}
	defer fd.Close()
	cmd := exec.Command(path, "serve")
	cmd.ExtraFiles = []*os.File{fd}
	cmd.Stderr = os.Stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	for _, pair := range os.Environ() {
		k, _, _ := strings.Cut(pair, "=")
		if k == "TZ" || k == "PATH" || k == "SSL_CERT_FILE" || k == "SSL_CERT_DIR" || strings.HasPrefix(k, "BROKA_") {
			switch k {
			case "BROKA_TRAINER_TOKEN", "BROKA_LAB_KEY", "BROKA_RELEASE_SEED", "BROKA_CF_TOKEN", "BROKA_BOOTSTRAP", "BROKA_PRESET", "BROKA_NAME", "BROKA_PASSWORD", "BROKA_EMAIL", "BROKA_TRUSTED_PROXIES", "BROKA_BLOG_DSN", "BROKA_BLOG_URL", "BROKA_ENGINE_FD":
				continue
			}
			cmd.Env = append(cmd.Env, pair)
		}
	}
	if d.name == "forum" {
		cmd.Env = append(cmd.Env, "DATABASE_URL="+os.Getenv("DATABASE_URL"), "BASE_URL="+d.base, "BROKA_BLOG_URL="+os.Getenv("BROKA_BLOG_URL"))
		if os.Getenv("BROKA_BLOG_DSN") != "" {
			cmd.Env = append(cmd.Env, "BROKA_BLOG_URL="+d.base+"/blog")
		}
	} else {
		dsn := os.Getenv("BROKA_BLOG_DSN")
		if dsn == "" {
			dsn = os.Getenv("DATABASE_URL")
		}
		cmd.Env = append(cmd.Env, "BROKA_BLOG_DSN="+dsn, "BROKA_BLOG_URL="+d.base)
		if os.Getenv("DATABASE_URL") != "" && strings.HasSuffix(d.base, "/blog") && os.Getenv("BROKA_FORUM_URL") == "" {
			cmd.Env = append(cmd.Env, "BROKA_FORUM_URL="+strings.TrimSuffix(d.base, "/blog"))
		}
	}
	cmd.Env = append(cmd.Env, "BROKA_ENGINE_FD=3")
	if e = cmd.Start(); e != nil {
		return nil, e
	}
	cleanup = false
	tr := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "unix", sock)
	}, MaxIdleConnsPerHost: 32, IdleConnTimeout: 45 * time.Second, ResponseHeaderTimeout: 70 * time.Second}
	p := &process{digest: digest, cmd: cmd, dead: make(chan struct{}), transport: tr}
	go func() { _ = cmd.Wait(); close(p.dead); os.RemoveAll(dir) }()
	p.proxy = &httputil.ReverseProxy{Transport: tr, Rewrite: func(pr *httputil.ProxyRequest) {
		pr.Out.URL.Scheme = "http"
		pr.Out.URL.Host = "localhost"
		pr.Out.Header.Set("X-Broka-Peer", pr.In.RemoteAddr)
	}}
	req, _ := http.NewRequestWithContext(ctx, "GET", "http://localhost"+d.prefix+"/healthz", nil)
	res, e := tr.RoundTrip(req)
	if e == nil {
		res.Body.Close()
		if res.StatusCode == 200 {
			return p, nil
		}
	}
	p.stop()
	return nil, errors.New("failed readiness check")
}
