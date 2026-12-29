package blog

import (
	"broka/internal/library"
	"context"
	"os"

	"github.com/jackc/pgx/v5"
)

func (a *App) SetupPackages(ctx context.Context, tx pgx.Tx, uid int64) error {
	p := library.Panel{Admin: true, UID: uid, Templates: a.tpl, Blog: true}
	return p.Bootstrap(ctx, tx, os.Getenv("BROKA_PRESET"), os.Getenv("BROKA_BUILD"))
}

func extensionPage(p *page) {
	p.limit("package", 100)
	guard(p.library().Page(p.Context(), p.Request, p.d, p.l.Code, p.d["CSRF"].(string)))
	if library.JSONResult(p.w, p.d) {
		return
	}
	if p.Method == "POST" {
		p.redirect("/x/" + p.PathValue("addon"))
		return
	}
	p.render("extension-page", p.d["ExtensionTitle"].(string))
}
