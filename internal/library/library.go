// Package library implements the shared Forum, Messenger and Blog media policy.
package library

import (
	"broka/internal/catalog"

	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type M = map[string]any
type Panel struct {
	Runtime     *Engine
	Templates   *template.Template
	Standalone  bool
	DB          *pgxpool.Pool
	Blog, Admin bool
	UID         int64
	Prefix      string
	Config      M
}

func (p Panel) names() (string, string, string, string) {
	if p.Blog {
		return "blog_settings", "blog_addons", "blog_recordings", "blog_audit"
	}
	return "config", "addons", "recordings", "audit"
}
func Enabled(c M, id string) bool {
	if v, ok := c["_features"].(map[string]bool); ok {
		return v[id]
	}
	switch list := c["extensions"].(type) {
	case []string:
		return slices.Contains(list, id)
	case []any:
		return slices.Contains(list, any(id))
	}
	return false
}
func (p Panel) Load(ctx context.Context, d M) *template.Template {
	t := p.attach(ctx, d)
	d["HasPlayer"] = Enabled(p.Config, "player")

	d["BlogSide"] = p.Blog
	d["P"] = p.Prefix
	return t
}
func (p Panel) Management(ctx context.Context, d M, refresh bool) {
	_, addons, records, _ := p.names()
	rows, e := p.DB.Query(ctx, "SELECT id,version,digest FROM "+addons+" ORDER BY id")
	must(e)
	installed, err := pgx.CollectRows(rows, pgx.RowToMap)
	must(err)
	active := p.snapshot(ctx).entries
	var list []M
	for _, row := range installed {
		id := row["id"].(string)
		item, ok := active[id]
		if p.Standalone && !ok {
			continue
		}
		row["active"] = ok
		if ok {
			row["name"], row["english"] = item.Name, item.English
			blocked := []string{}
			for name, v := range active {
				if slices.Contains(v.Requires, id) {
					blocked = append(blocked, name)
				}
			}
			slices.Sort(blocked)
			row["blocked"] = blocked
		}
		list = append(list, row)
	}
	d["Installed"] = list
	d["CloudReady"] = Storage().Ready()
	d["Edge"], _ = CDN()
	d["AllowedHosts"] = os.Getenv("BROKA_MEDIA_HOSTS")
	d["RunningRelease"] = os.Getenv("BROKA_BUILD")
	d["CatalogReady"] = catalog.PackageSource() != ""
	var count, size int64
	must(p.DB.QueryRow(ctx, "SELECT count(*),COALESCE(sum(bytes),0) FROM "+records).Scan(&count, &size))
	d["ObjectCount"] = count
	d["Megabytes"] = fmt.Sprintf("%.1f", float64(size)/(1<<20))
	if refresh {
		p.catalog(ctx, d)
	}
}
func must(e error) {
	if e != nil {
		panic(e)
	}
}
func (p Panel) Manage(ctx context.Context, r *http.Request) int {
	if !p.Admin {
		return 403
	}
	config, _, _, audit := p.names()
	action, id := r.PostFormValue("action"), r.PostFormValue("item")
	if action != "policy" {
		return p.changePackages(ctx, action, id, r.PostFormValue("digest"))
	}
	tx, e := p.DB.Begin(ctx)
	must(e)
	defer tx.Rollback(context.Background())
	id = "media"
	mode := r.PostFormValue("backend")
	size, e := strconv.Atoi(r.PostFormValue("size"))
	if e != nil || size < 1 || size > 32 || !(mode == "local" || mode == "s3" && Storage().Ready()) {
		return 422
	}
	_, e = tx.Exec(ctx, "UPDATE "+config+" SET storage=$1,remote_media=$2,media_mb=$3,library_members=$4", mode, r.PostFormValue("remote") == "on", size, r.PostFormValue("allow") == "on")
	must(e)
	_, e = tx.Exec(ctx, "INSERT INTO "+audit+"(uid,action,target) VALUES($1,$2,0)", p.UID, action+"."+id)
	must(e)
	must(tx.Commit(ctx))
	return 0
}

var uuid = regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")

func Labels(raw string) (map[string]string, error) {
	labels := map[string]string{}
	if raw == "" {
		return labels, nil
	}
	if json.Unmarshal([]byte(raw), &labels) != nil || labels == nil || len(labels) > 250 {
		return nil, errors.New("invalid labels")
	}
	for k, v := range labels {
		if len(k) < 1 || len(k) > 300 || len(v) < 1 || len(v) > 380 {
			return nil, errors.New("invalid length")
		}
	}
	return labels, nil
}

// Cache at most one fragment per listener. PostgreSQL can slice EXTERNAL
// bytea values without decompressing or transferring the entire object.
