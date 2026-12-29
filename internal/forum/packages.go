package forum

import (
	"broka/internal/library"
	"context"
	"github.com/jackc/pgx/v5"
	"net/http"
	"os"
	"strings"
)

func (r *request) has(id string) bool { return library.Enabled(r.data["Config"].(M), id) }
func (r *request) requirePackage(id string) {
	if !r.has(id) {
		missing()
	}
}
func (r *request) checkPackage() {
	pattern := r.Pattern
	switch pattern {
	case "GET /sound", "POST /sound", "GET /play/{id}":
		r.requirePackage("player")
	case "GET /feed.xml":
		r.requirePackage("syndication")
	case "GET /gallery":
		r.requirePackage("gallery")
	case "GET /library", "GET /download/{id}", "POST /resources/{id}":
		r.requirePackage("resources")
	case "GET /upgrades", "POST /checkout":
		r.requirePackage("memberships")
	case "GET /activity", "POST /collections":
		r.requirePackage("activity")
	case "GET /rooms", "POST /rooms", "GET /messages", "POST /messages", "GET /chat", "POST /chat":
		r.requirePackage("messenger")
	case "POST /api/v1/telegram":
		r.requirePackage("telegram")
	case "POST /t/{id}/action":
		switch r.PostForm.Get("action") {
		case "vote":
			r.requirePackage("polls")
		case "bookmark":
			r.requirePackage("bookmarks")
		}
	case "POST /p/{id}":
		if r.PostForm.Get("reaction") != "" {
			r.requirePackage("reactions")
		}
	case "POST /device":
		r.requirePackage("push")
	case "POST /admin":
		switch r.PostForm.Get("action") {
		case "channel":
			r.requirePackage("messenger")
		case "services":
			if !r.has("messenger") && !r.has("bridge") {
				missing()
			}
		case "team":
			if r.PostForm.Get("price") != "" {
				r.requirePackage("memberships")
			}
		case "emoji", "toggle-emoji":
			r.requirePackage("reactions")
		}
	}
	if strings.Contains(pattern, " /messenger") {
		r.requirePackage("messenger")
	}
	if strings.Contains(pattern, " /api/v1/topics") {
		r.requirePackage("api")
	}
	if pattern == "GET /{$}" || pattern == "GET /api/v1/topics" {
		q := r.URL.Query()
		if q.Get("filter") == "saved" {
			r.requirePackage("bookmarks")
		}
		if q.Get("poll") == "1" {
			r.requirePackage("polls")
		}
		for _, k := range []string{"minimum", "after", "titles", "by"} {
			if q.Get(k) != "" {
				r.requirePackage("search")
			}
		}
	}
}

// Native webhook handlers do not pass through the page renderer.
func (a *App) withPackage(id string, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, q *http.Request) {
		cfg := M{}
		var epoch int64
		if err := a.DB.QueryRow(q.Context(), "SELECT bundle_epoch FROM config").Scan(&epoch); err != nil {
			http.Error(w, "unavailable", 503)
			return
		}
		cfg["bundle_epoch"] = epoch
		p := library.Panel{DB: a.DB, Config: cfg, Runtime: &a.packages, Templates: a.tpl, Standalone: a.MessengerOnly}
		if !p.Active(q.Context(), id) {
			http.NotFound(w, q)
			return
		}
		h(w, q)
	}
}

func SetupPackages(ctx context.Context, tx pgx.Tx, uid int64) error {
	p := library.Panel{Admin: true, UID: uid, Templates: PackageTemplates()}
	return p.Bootstrap(ctx, tx, os.Getenv("BROKA_PRESET"), os.Getenv("BROKA_BUILD"))
}
