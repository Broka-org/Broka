// Package identity implements the private, two-peer Broka sign-in protocol.
// Public URLs and trust keys come from the operator, never from browser input.
package identity

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"broka/internal/exchange"

	"github.com/jackc/pgx/v5/pgxpool"
)

const RPC = "/sso/exchange"

var (
	Denied      = errors.New("identity request rejected")
	Unavailable = errors.New("identity peer unavailable")
	Conflict    = errors.New("existing identity requires local sign-in")
)

type Node struct {
	DB                        *pgxpool.Pool
	Forum                     bool
	Base, Peer, Endpoint, Key string
}

func (n Node) Ready() bool {
	return len(n.Key) >= 32 && n.Base != n.Peer && exchange.SafeURL(n.Base) && exchange.SafeURL(n.Peer) && (n.Endpoint == "" || exchange.SafeURL(n.Endpoint))
}
func (n Node) Origin() string {
	if !n.Ready() {
		return ""
	}
	u, e := url.Parse(n.Peer)
	if e != nil || strings.ContainsAny(u.Host, ";'*") {
		return ""
	}
	return u.Scheme + "://" + u.Host
}
func (n Node) Enabled(c map[string]any) bool {
	return n.Ready() && c["sso_enabled"] == true && c["sso_peer"] == n.Peer
}
func Nonce() string {
	var b [32]byte
	rand.Read(b[:])
	return base64.RawURLEncoding.EncodeToString(b[:])
}
func Hash(v string) []byte { d := sha256.Sum256([]byte(v)); return d[:] }
func opaque(s string) bool {
	if len(s) != 43 {
		return false
	}
	_, err := base64.RawURLEncoding.Strict().DecodeString(s)
	return err == nil
}

type Profile struct {
	Subject  string `json:"sub"`
	Grant    string `json:"grant"`
	Name     string `json:"name,omitempty"`
	Email    string `json:"contact,omitempty"`
	Verified bool   `json:"verified,omitempty"`
	Display  string `json:"display,omitempty"`
	Session  string `json:"session,omitempty"`
	Sync     bool   `json:"sync,omitempty"`
}
type Message struct {
	Action                           string `json:"action"`
	State, Challenge, Code, Verifier string
	Link                             bool
	Profile                          Profile
	Batch                            []Profile
	Enabled, Profiles, Reverse       bool
}
type envelope struct {
	Source, Target, Nonce string
	Time                  int64
	Message               Message
}

func mac(key, purpose, value string) []byte {
	h := hmac.New(sha256.New, []byte(key))
	h.Write([]byte("broka.identity.v1\n" + purpose + "\n" + value))
	return h.Sum(nil)
}
func (n Node) seal(purpose, nonce string, m Message) string {
	raw, _ := json.Marshal(envelope{n.Base, n.Peer, nonce, time.Now().Unix(), m})
	enc := base64.RawURLEncoding.EncodeToString(raw)
	return enc + "." + base64.RawURLEncoding.EncodeToString(mac(n.Key, purpose, enc))
}
func (n Node) open(purpose, raw string) (envelope, error) {
	var e envelope
	data, sig, ok := strings.Cut(raw, ".")
	if !ok || !n.Ready() {
		return e, Denied
	}
	tag, err := base64.RawURLEncoding.Strict().DecodeString(sig)
	if err != nil || !hmac.Equal(tag, mac(n.Key, purpose, data)) {
		return e, Denied
	}
	b, err := base64.RawURLEncoding.DecodeString(data)
	now := time.Now().Unix()
	age := int64(60)
	if purpose == "authorize" {
		age = 300
	}
	if err != nil || json.Unmarshal(b, &e) != nil || !opaque(e.Nonce) || e.Source != n.Peer || e.Target != n.Base || e.Time < now-age || e.Time > now+30 {
		return e, Denied
	}
	return e, nil
}

var client = &http.Client{
	Timeout:       4 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	Transport: &http.Transport{Proxy: http.ProxyFromEnvironment, MaxIdleConns: 64, MaxIdleConnsPerHost: 32, MaxConnsPerHost: 48, IdleConnTimeout: 60 * time.Second,
		TLSHandshakeTimeout: 3 * time.Second, ResponseHeaderTimeout: 3 * time.Second, MaxResponseHeaderBytes: 32768, DisableCompression: true, ForceAttemptHTTP2: true},
}

func (n Node) Call(ctx context.Context, m Message) (Message, error) {
	var zero Message
	if !n.Ready() {
		return zero, Unavailable
	}
	dst := n.Endpoint
	if dst == "" {
		dst = n.Peer
	}
	nonce := Nonce()
	req, err := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(dst, "/")+RPC, strings.NewReader(n.seal("request", nonce, m)))
	if err != nil {
		return zero, Unavailable
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	res, err := client.Do(req)
	if err != nil {
		return zero, Unavailable
	}
	defer res.Body.Close()
	if res.StatusCode == 403 {
		return zero, Denied
	}
	if res.StatusCode != 200 {
		return zero, Unavailable
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, 512<<10))
	if err != nil {
		return zero, Unavailable
	}
	reply, err := n.open("response", string(body))
	if err != nil || reply.Nonce != nonce || reply.Message.Action != m.Action {
		return zero, Denied
	}
	return reply.Message, nil
}
func (n Node) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !n.Ready() {
		http.NotFound(w, r)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 32<<10))
	if err != nil || r.Method != "POST" || bytes.ContainsAny(body, "\r\n") {
		w.WriteHeader(400)
		return
	}
	env, err := n.open("request", string(body))
	if err != nil {
		w.WriteHeader(403)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	out, err := n.handle(ctx, env.Message)
	if err != nil {
		if errors.Is(err, Denied) {
			w.WriteHeader(403)
		} else {
			w.WriteHeader(503)
		}
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	io.WriteString(w, n.seal("response", env.Nonce, out))
}
