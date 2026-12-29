package forum

import (
	"broka/internal/library"
	"context"
	"os"

	"github.com/jackc/pgx/v5"
)

func SetupPackages(ctx context.Context, tx pgx.Tx, uid int64) error {
	p := library.Panel{Admin: true, UID: uid, Templates: PackageTemplates()}
	return p.Bootstrap(ctx, tx, os.Getenv("BROKA_PRESET"), os.Getenv("BROKA_BUILD"))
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
