package blog

import (
	"broka/internal/library"
	"context"
	"github.com/jackc/pgx/v5"
	"os"
)

func (p *page) has(id string) bool { return library.Enabled(p.d["Config"].(data), id) }
func (p *page) checkPackage() {
	switch p.Pattern {
	case "GET /sound", "POST /sound", "GET /play/{id}":
		check(p.has("player"), 404)
	case "GET /feed.xml":
		check(p.has("syndication"), 404)
	case "POST /p/{slug}":
		check(p.has("comments"), 404)
	case "POST /studio":
		switch p.PostForm.Get("action") {
		case "moderate", "remove":
			check(p.has("comments"), 404)
		case "retry":
			check(p.has("bridge"), 404)
		}
	}
}

func (a *App) SetupPackages(ctx context.Context, tx pgx.Tx, uid int64) error {
	p := library.Panel{Admin: true, UID: uid, Templates: a.tpl, Blog: true}
	return p.Bootstrap(ctx, tx, os.Getenv("BROKA_PRESET"), os.Getenv("BROKA_BUILD"))
}

func (a *App) activeBridge(ctx context.Context) bool {
	var epoch int64
	if a.DB.QueryRow(ctx, "SELECT bundle_epoch FROM blog_settings WHERE sync AND 'bridge'=ANY(extensions)").Scan(&epoch) != nil {
		return false
	}
	p := library.Panel{Runtime: &a.packages, Templates: a.tpl, DB: a.DB, Blog: true, Config: data{"bundle_epoch": epoch}}
	return p.Active(ctx, "bridge")
}
