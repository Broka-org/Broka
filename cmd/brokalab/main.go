// Command brokalab is an isolated opt-in writing research service.
package main

import (
	"broka/internal/exchange"
	"broka/internal/platform"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"html/template"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"time"
)

//go:embed lab.html
var html string
var page = template.Must(template.New("lab").Parse(html))

const schema = `
SELECT pg_advisory_xact_lock(4781560);
CREATE TABLE IF NOT EXISTS lab_people(id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,login text UNIQUE NOT NULL,name text NOT NULL,pass text NOT NULL,admin boolean NOT NULL DEFAULT false,revision bigint NOT NULL DEFAULT 0);
CREATE TABLE IF NOT EXISTS lab_sessions(digest bytea PRIMARY KEY,uid bigint NOT NULL REFERENCES lab_people ON DELETE CASCADE,expires timestamptz NOT NULL DEFAULT now()+interval '8 hours');
CREATE TABLE IF NOT EXISTS lab_invites(digest bytea PRIMARY KEY,expires timestamptz NOT NULL DEFAULT now()+interval '1 day');
CREATE TABLE IF NOT EXISTS lab_models(uid bigint PRIMARY KEY REFERENCES lab_people ON DELETE CASCADE,kind text NOT NULL,consent text NOT NULL,allowed_at timestamptz NOT NULL DEFAULT now(),expires timestamptz NOT NULL DEFAULT now()+interval '30 days',sealed bytea NOT NULL);
CREATE TABLE IF NOT EXISTS lab_limits(k bytea PRIMARY KEY,n int NOT NULL,expires timestamptz NOT NULL);
`

type lab struct {
	db       *pgxpool.Pool
	cipher   cipher.AEAD
	base     string
	training chan struct{}
}

func digest(s string) []byte { d := sha256.Sum256([]byte(s)); return d[:] }
func random() string         { var b [32]byte; rand.Read(b[:]); return hex.EncodeToString(b[:]) }
func must(e error) {
	if e != nil {
		panic(e)
	}
}
func ensure(b bool, n int) {
	if !b {
		panic(n)
	}
}
func (l *lab) clean(ctx context.Context) {
	for _, t := range []string{"lab_sessions", "lab_invites", "lab_models", "lab_limits"} {
		_, e := l.db.Exec(ctx, "DELETE FROM "+t+" WHERE expires<=now()")
		if e != nil {
			log.Print("lab cleanup unavailable")
		}
	}
}
func (l *lab) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'; form-action 'self'; base-uri 'none'")
	w.Header().Set("Cache-Control", "private,no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if strings.HasPrefix(l.base, "https:") {
		w.Header().Set("Strict-Transport-Security", "max-age=31536000")
	}
	defer func() {
		if e := recover(); e != nil {
			n, ok := e.(int)
			if !ok {
				n = 500
				log.Print("lab request failed")
			}
			http.Error(w, http.StatusText(n), n)
		}
	}()
	ctx, cancel := context.WithTimeout(r.Context(), 16*time.Second)
	defer cancel()
	if r.URL.Path == "/healthz" {
		ensure(l.db.Ping(ctx) == nil, 503)
		fmt.Fprintln(w, "ok")
		return
	}
	ensure(r.URL.Path == "/" && (r.Method == "GET" || r.Method == "POST"), 404)
	cookie := func(key string) string {
		c, e := r.Cookie("lab_" + key)
		if e == nil {
			return c.Value
		}
		return ""
	}
	set := func(key, v string, age int) {
		http.SetCookie(w, &http.Cookie{Name: "lab_" + key, Value: v, HttpOnly: true, Path: "/", Secure: strings.HasPrefix(l.base, "https:"), SameSite: http.SameSiteStrictMode, MaxAge: age})
	}
	csrf := cookie("csrf")
	if len(csrf) != 64 {
		csrf = random()
		set("csrf", csrf, 28800)
	}
	token := digest(cookie("sid"))
	var uid, rev int64
	var admin bool
	var name string
	e := l.db.QueryRow(ctx, "SELECT p.id,p.admin,p.name,p.revision FROM lab_people p JOIN lab_sessions s ON s.uid=p.id WHERE s.digest=$1 AND s.expires>now()", token).Scan(&uid, &admin, &name, &rev)
	if !errors.Is(e, pgx.ErrNoRows) {
		must(e)
	}
	en := r.URL.Query().Get("lang") == "en"
	d := map[string]any{"CSRF": csrf, "User": name, "Admin": admin, "EN": en}
	done := func() {
		dest := "/"
		if en {
			dest = "/?lang=en"
		}
		http.Redirect(w, r, dest, 303)
	}
	if r.Method == "POST" {
		r.Body = http.MaxBytesReader(w, r.Body, 200<<10)
		ensure(r.Header.Get("Origin") == l.base && r.ParseForm() == nil && subtle.ConstantTimeCompare([]byte(csrf), []byte(r.PostForm.Get("csrf"))) == 1, 403)
		val := r.PostForm.Get
		op := val("action")
		ip, _, _ := net.SplitHostPort(r.RemoteAddr)
		var n int
		must(l.db.QueryRow(ctx, `INSERT INTO lab_limits VALUES($1,1,now()+interval '1 minute') ON CONFLICT(k) DO UPDATE SET n=CASE WHEN lab_limits.expires<now() THEN 1 ELSE lab_limits.n+1 END, expires=CASE WHEN lab_limits.expires<now() THEN excluded.expires ELSE lab_limits.expires END RETURNING n`, digest(ip)).Scan(&n))
		ensure(n <= 30, 429)
		if op == "login" || op == "join" {
			login := strings.ToLower(strings.TrimSpace(val("login")))
			pass := val("password")
			ensure(uid == 0 && len(pass) <= 256 && len(login) <= 254, 403)
			if op == "join" {
				ensure(platform.ValidName.MatchString(login) && platform.ValidPassword(pass), 422)
				hash := platform.Hash(pass)
				e = l.db.QueryRow(ctx, "WITH claim AS (DELETE FROM lab_invites WHERE digest=$1 AND expires>now() RETURNING 1) INSERT INTO lab_people(login,name,pass) SELECT $2,$2,$3 FROM claim RETURNING id", digest(strings.TrimSpace(val("invite"))), login, hash).Scan(&uid)
				ensure(e == nil, 403)
			} else {
				var hash string
				e = l.db.QueryRow(ctx, "SELECT id,pass FROM lab_people WHERE login=$1", login).Scan(&uid, &hash)
				ensure(platform.Verify(pass, hash) && e == nil, 403)
			}
			sid := random()
			_, e = l.db.Exec(ctx, "INSERT INTO lab_sessions(digest,uid) VALUES($1,$2)", digest(sid), uid)
			must(e)
			set("sid", sid, 28800)
			set("csrf", random(), 28800)
			done()
			return
		}
		ensure(uid > 0, 401)
		switch op {
		case "logout":
			_, e = l.db.Exec(ctx, "DELETE FROM lab_sessions WHERE digest=$1", token)
			must(e)
			set("sid", "", -1)
			done()
			return
		case "invite":
			ensure(admin, 403)
			key := random()
			_, e = l.db.Exec(ctx, "INSERT INTO lab_invites(digest) VALUES($1)", digest(key))
			must(e)
			d["Invite"] = key
		case "withdraw", "erase":
			must(pgx.BeginFunc(ctx, l.db, func(tx pgx.Tx) error {
				if op == "erase" {
					if admin {
						return errors.New("keep owner")
					}
					_, e := tx.Exec(ctx, "DELETE FROM lab_people WHERE id=$1", uid)
					return e
				}
				if _, e := tx.Exec(ctx, "UPDATE lab_people SET revision=revision+1 WHERE id=$1", uid); e != nil {
					return e
				}
				_, e := tx.Exec(ctx, "DELETE FROM lab_models WHERE uid=$1", uid)
				return e
			}))
			if op == "erase" {
				set("sid", "", -1)
			}
			done()
			return
		case "train":
			ensure(val("consent") == "v1" && val("rights") == "on", 403)
			kind := val("kind")
			ensure(kind == "self" || kind == "archive", 422)
			select {
			case l.training <- struct{}{}:
				defer func() { <-l.training }()
			default:
				panic(429)
			}
			raw := strings.TrimSpace(val("text"))
			ensure(!strings.ContainsAny(raw, "@<>") && !strings.Contains(raw, "://"), 422)
			m, err := train(ctx, raw)
			if err != nil {
				d["Invalid"] = true
				break
			}
			if input := strings.TrimSpace(val("rhythm")); input != "" {
				ensure(val("analyze") == "on" && kind == "self", 403)
				ensure(json.Unmarshal([]byte(input), &m.Rhythm) == nil && len(m.Rhythm) == 5, 422)
				total := 0
				for i, n := range m.Rhythm {
					ensure(n >= 0 && n <= 30, 422)
					if i < 4 {
						total += n
					}
				}
				ensure(total > 0 && total <= 30 && m.Rhythm[4] <= total, 422)
			}
			b, err := json.Marshal(m)
			must(err)
			nonce := make([]byte, l.cipher.NonceSize())
			rand.Read(nonce)
			data := l.cipher.Seal(nonce, nonce, b, []byte(fmt.Sprintf("%d/%s/v1", uid, kind)))
			must(pgx.BeginFunc(ctx, l.db, func(tx pgx.Tx) error {
				tag, e := tx.Exec(ctx, "UPDATE lab_people SET revision=revision+1 WHERE id=$1 AND revision=$2", uid, rev)
				if e != nil {
					return e
				}
				ensure(tag.RowsAffected() == 1, 409)
				_, e = tx.Exec(ctx, `INSERT INTO lab_models(uid,kind,consent,sealed) VALUES($1,$2,'v1',$3) ON CONFLICT(uid) DO UPDATE SET sealed=excluded.sealed,kind=excluded.kind,allowed_at=now(),expires=excluded.expires,consent=excluded.consent`, uid, kind, data)
				return e
			}))
			done()
			return
		case "reply":
			ensure(len(val("topic")) < 1000, 422)
		default:
			panic(422)
		}
	}
	if uid > 0 {
		var b []byte
		var kind string
		var until time.Time
		e := l.db.QueryRow(ctx, "SELECT sealed,kind,expires FROM lab_models WHERE uid=$1 AND expires>now() AND consent='v1'", uid).Scan(&b, &kind, &until)
		if e == nil {
			n := l.cipher.NonceSize()
			ensure(len(b) > n, 500)
			plain, e := l.cipher.Open(nil, b[:n], b[n:], []byte(fmt.Sprintf("%d/%s/v1", uid, kind)))
			must(e)
			var m model
			must(json.Unmarshal(plain, &m))
			d["Model"] = m
			d["Until"] = until.UTC().Format("2006-01-02 15:04 UTC")
			d["Kind"] = kind
			if r.Method == "POST" && r.PostForm.Get("action") == "reply" {
				d["Topic"] = r.PostForm.Get("topic")
				d["Reply"] = m.reply(r.PostForm.Get("topic"))
			}
		} else if !errors.Is(e, pgx.ErrNoRows) {
			must(e)
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if e := page.Execute(w, d); e != nil {
		log.Print("render error")
	}
}
func main() {
	ctx := context.Background()
	key, e := hex.DecodeString(os.Getenv("BROKA_LAB_KEY"))
	if e != nil || len(key) != 32 {
		log.Fatal("set BROKA_LAB_KEY to a dedicated 32 byte hex key")
	}
	block, e := aes.NewCipher(key)
	must(e)
	box, e := cipher.NewGCM(block)
	must(e)
	db, e := pgxpool.New(ctx, os.Getenv("DATABASE_URL"))
	must(e)
	defer db.Close()
	must(pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error { _, e := tx.Exec(ctx, schema); return e }))
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "migrate":
			return
		case "admin":
			mail, name, pass := os.Getenv("BROKA_EMAIL"), os.Getenv("BROKA_NAME"), os.Getenv("BROKA_PASSWORD")
			if !platform.ValidAccount(name, mail) || !platform.ValidPassword(pass) {
				log.Fatal("invalid administrator")
			}
			tag, e := db.Exec(ctx, "INSERT INTO lab_people(login,name,pass,admin) SELECT lower($1),$2,$3,true WHERE NOT EXISTS(SELECT FROM lab_people)", mail, name, platform.Hash(pass))
			if e != nil || tag.RowsAffected() != 1 {
				log.Fatal("use an empty database")
			}
			return
		case "serve":
		default:
			log.Fatal("use migrate, admin or serve")
		}
	}
	base := strings.TrimSuffix(os.Getenv("BASE_URL"), "/")
	if !exchange.SafeURL(base) {
		log.Fatal("invalid BASE_URL")
	}
	app := &lab{db, box, base, make(chan struct{}, 2)}
	app.clean(ctx)
	go func() {
		for range time.Tick(10 * time.Minute) {
			app.clean(ctx)
		}
	}()
	addr := os.Getenv("LISTEN")
	if addr == "" {
		addr = "127.0.0.1:3003"
	}
	h, e := platform.ProxyHandler(app, os.Getenv("BROKA_TRUSTED_PROXIES"))
	must(e)
	s := http.Server{Addr: addr, Handler: h, ReadHeaderTimeout: 4 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 25 * time.Second, IdleTimeout: 30 * time.Second}
	log.Fatal(s.ListenAndServe())
}
