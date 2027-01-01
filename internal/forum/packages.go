package forum

import (
	"broka/internal/library"
	"context"
	"os"

	"github.com/jackc/pgx/v5"
)

func SetupPackages(ctx context.Context, tx pgx.Tx, uid int64) error {
	p := library.Panel{Admin: true, UID: uid, Templates: PackageTemplates()}
	preset, build := os.Getenv("BROKA_PRESET"), os.Getenv("BROKA_BUILD")
	suite := preset == "ai-suite" || os.Getenv("BROKA_AI_INSTALL") == "yes"
	if preset == "ai-suite" {
		preset = "modern"
	}
	if err := p.Bootstrap(ctx, tx, preset, build); err != nil {
		return err
	}
	if os.Getenv("BROKA_MESSAGES_INSTALL") == "yes" && preset != "*" {
		if err := p.Bootstrap(ctx, tx, "messenger", build); err != nil {
			return err
		}
	}
	if suite && preset != "*" {
		return p.Bootstrap(ctx, tx, "ai-suite", build)
	}
	return nil
}

func extensionPage(r *request) {
	r.limit("package", 100)
	guard(r.library().Page(r.Context, r.Request, r.data, r.loc.Code, r.csrf))
	if library.JSONResult(r.w, r.data) {
		return
	}
	if r.Method == "POST" {
		r.redirect("/x/" + r.PathValue("addon"))
		return
	}
	r.render("extension-page", r.data["ExtensionTitle"].(string))
}
