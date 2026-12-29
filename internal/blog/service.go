// Package blog is a standalone publication server. No Forum DB or cookies are needed.
package blog

import (
	"broka/internal/exchange"
	"broka/internal/library"
	"broka/internal/platform"
	"broka/web"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed schema.sql
var schema string

//go:embed media.sql
var mediaSchema string

//go:embed identity.sql
var identitySchema string

//go:embed revocations.sql
var revocationsSchema string

//go:embed favicon.sql
var faviconSchema string

//go:embed extensions.sql
var extensionSchema string

//go:embed offload.sql
var offloadSchema string

//go:embed engine.sql
var engineSchema string

//go:embed runtime.sql
var runtimeSchema string

//go:embed packages.sql
var packagesSchema string

//go:embed receipt.sql
var receiptSchema string

type Config struct{ Base, Forum, Key, Endpoint, IdentityKey string }
type App struct {
	packages library.Engine
	Config
	DB      *pgxpool.Pool
	prefix  string
	tpl     *template.Template
	uploads chan struct{}
}

func Open(ctx context.Context, dsn string, c Config) (*App, error) {
	if c.IdentityKey != "" && (len(c.IdentityKey) < 32 || c.Key == c.IdentityKey) {
		return nil, errors.New("BROKA_IDENTITY_KEY needs a separate secret of at least 32 bytes")
	}
	c.Base = strings.TrimRight(c.Base, "/")
	c.Forum = strings.TrimRight(c.Forum, "/")
	if !exchange.SafeURL(c.Base) || (c.Forum != "" && !exchange.SafeURL(c.Forum)) || (c.Key != "" && (len(c.Key) < 32 || c.Forum == "")) {
		return nil, fmt.Errorf("invalid blog or forum URL or signing key")
	}
	if c.Endpoint == "" {
		c.Endpoint = c.Forum
	}
	if c.Endpoint != "" && !exchange.SafeURL(c.Endpoint) {
		return nil, fmt.Errorf("forum endpoint must be HTTPS or loopback")
	}
	u, _ := url.Parse(c.Base)
	db, e := pgxpool.New(ctx, dsn)
	if e != nil {
		return nil, e
	}
	a := &App{Config: c, DB: db, prefix: u.Path, uploads: make(chan struct{}, 3)}
	e = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		if _, e := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(4732090);CREATE TABLE IF NOT EXISTS blog_migrations(version int PRIMARY KEY)"); e != nil {
			return e
		}
		for idx, sql := range []string{schema, mediaSchema, identitySchema, revocationsSchema, faviconSchema, extensionSchema, offloadSchema, receiptSchema, packagesSchema, runtimeSchema, engineSchema} {
			var exists bool
			if e := tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM blog_migrations WHERE version=$1)", idx+1).Scan(&exists); e != nil {
				return e
			}
			if !exists {
				if _, e := tx.Exec(ctx, sql); e != nil {
					return e
				}
				if _, e := tx.Exec(ctx, "INSERT INTO blog_migrations VALUES($1)", idx+1); e != nil {
					return e
				}
			}
		}
		return nil
	})
	if e != nil {
		db.Close()
		return nil, e
	}
	a.tpl, e = PackageTemplates()
	if e != nil {
		db.Close()
		return nil, e
	}
	return a, nil
}
func (a *App) CreateAdmin(ctx context.Context, name, email, pass string) error {
	if !platform.ValidAccount(name, email) || !platform.ValidPassword(pass) {
		return errors.New("invalid owner name, email or password")
	}
	_, err := a.DB.Exec(ctx, "INSERT INTO blog_people(name,email,pass,admin) VALUES($1,lower($2),$3,true)", name, email, platform.Hash(pass))
	return err
}
func (a *App) Run(ctx context.Context) {
	if a.Key == "" && !a.federation().Ready() {
		return
	}
	go a.federation().RunRevocations(ctx)
	t := time.NewTicker(4 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if _, e := a.SyncAccounts(ctx); e != nil && ctx.Err() == nil {
				slog.Warn("account sync deferred")
			}
		}
	}
}
func PackageTemplates() (*template.Template, error) {
	return template.New("blog").Funcs(template.FuncMap{"T": platform.Display.T, "N": platform.Display.Number, "md": platform.Markdown, "list": func(v ...any) []any { return v }, "plus": func(n int64, d int64) int64 { return n + d }}).ParseFS(web.FS, "blog/*.html", "templates/display.html", "templates/identity.html", "templates/extension.html")
}
