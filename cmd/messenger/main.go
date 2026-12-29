// Command messenger runs the messaging routes with their own HTTP origin,
// either on an independent store or on a trusted Forum cluster.
package main

import (
	"broka/internal/exchange"
	"broka/internal/forum"
	"broka/internal/platform"
	"broka/internal/store"
	"context"
	"encoding/hex"
	"errors"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
func get(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
func run() error {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	action := "serve"
	if len(os.Args) > 1 {
		action = os.Args[1]
	}
	switch action {
	case "migrate", "admin", "serve":
	default:
		return errors.New("unknown command")
	}
	dsn := os.Getenv("BROKA_MESSENGER_DSN")
	if dsn == "" {
		return errors.New("set BROKA_MESSENGER_DSN to a dedicated PostgreSQL database or explicitly select the Forum database")
	}
	base := strings.TrimRight(get("BROKA_MESSENGER_URL", "http://localhost:3002"), "/")
	u, e := url.Parse(base)
	if e != nil || u.Path != "" || !exchange.SafeURL(base) {
		return errors.New("use an HTTPS Messenger origin or local loopback")
	}
	if e = platform.LoadPacks(os.Getenv("BROKA_LANG_DIR")); e != nil {
		return e
	}
	db, e := store.Open(ctx, dsn)
	if e != nil {
		return e
	}
	defer db.Close()
	var key []byte
	if k := os.Getenv("BROKA_MFA_KEY"); k != "" {
		key, e = hex.DecodeString(k)
		if e != nil || len(key) != 32 {
			return errors.New("BROKA_MFA_KEY needs 64 hex characters")
		}
	}
	switch action {
	case "migrate":
		return nil
	case "admin":
		name, email, pw := get("BROKA_NAME", "Admin"), strings.ToLower(os.Getenv("BROKA_EMAIL")), os.Getenv("BROKA_PASSWORD")
		if !platform.ValidAccount(name, email) || !platform.ValidPassword(pw) {
			return errors.New("invalid administrator details")
		}
		_, e = db.Exec(ctx, "INSERT INTO users(name,email,pass,role) VALUES($1,$2,$3,'admin')", name, email, platform.Hash(pw))
		return e
	case "serve":
	default:
		return errors.New("choose serve, migrate or admin")
	}
	app := forum.App{DB: db, Base: base, MessengerOnly: true, MFAKey: key}
	srv := http.Server{Addr: get("LISTEN", ":3002"), Handler: app.Handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 60 * time.Second, WriteTimeout: 75 * time.Second, IdleTimeout: 60 * time.Second}
	wrapped, proxyError := platform.ProxyHandler(srv.Handler, os.Getenv("BROKA_TRUSTED_PROXIES"))
	if proxyError != nil {
		return proxyError
	}
	srv.Handler = wrapped
	done := make(chan struct{})
	go func() {
		<-ctx.Done()
		defer close(done)
		c, stop := context.WithTimeout(context.Background(), 15*time.Second)
		defer stop()
		srv.Shutdown(c)
	}()
	log.Printf("Broka Messenger listening on %s", srv.Addr)
	if e = srv.ListenAndServe(); e != http.ErrServerClosed {
		return e
	}
	<-done
	return nil
}
