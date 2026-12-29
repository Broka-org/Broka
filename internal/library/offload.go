package library

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func ImageOrigin() string {
	if origin, _ := CDN(); origin != "" {
		return origin
	}
	if c := Storage(); c.Ready() {
		return c.Endpoint
	}
	return ""
}
func (p Panel) CloudImage(w http.ResponseWriter, r *http.Request, row M) int {
	k, ok := row["object_key"].(string)
	if !ok {
		return 404
	}
	u := downloadURL(k)
	if u == "" {
		return 503
	}
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "private, no-store")
	http.Redirect(w, r, u, http.StatusTemporaryRedirect)
	return 0
}

// JPEG uploads remain available locally until the remote store accepts the PUT.
// SKIP LOCKED coordinates workers across replicas. Retries reuse the same object key.
func Offload(ctx context.Context, db *pgxpool.Pool, blog bool) {
	c := Storage()
	if !c.Ready() {
		return
	}
	tables := []string{"posts", "media", "retired_objects"}
	if blog {
		tables = []string{"blog_covers", "blog_retired_objects"}
	}
	for ctx.Err() == nil {
		work := false
		for _, table := range tables {
			col := "picture"
			if table == "blog_covers" {
				col = "body"
			}
			purge := table == "retired_objects" || table == "blog_retired_objects"
			err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
				var key string
				var body []byte
				var e error
				if purge {
					e = tx.QueryRow(ctx, "SELECT object_key FROM "+table+" LIMIT 1 FOR UPDATE SKIP LOCKED").Scan(&key)
				} else {
					e = tx.QueryRow(ctx, "SELECT object_key,"+col+" FROM "+table+" WHERE object_key IS NOT NULL AND "+col+" IS NOT NULL ORDER BY object_key LIMIT 1 FOR UPDATE SKIP LOCKED").Scan(&key, &body)
				}
				if errors.Is(e, pgx.ErrNoRows) {
					return nil
				}
				if e != nil {
					return e
				}
				if purge {
					if e = c.change(ctx, "DELETE", key, "", nil); e != nil {
						return e
					}
					_, e = tx.Exec(ctx, "DELETE FROM "+table+" WHERE object_key=$1", key)
				} else {
					if e = c.change(ctx, "PUT", key, "image/jpeg", body); e != nil {
						return e
					}
					_, e = tx.Exec(ctx, "UPDATE "+table+" SET "+col+"=NULL WHERE object_key=$1 AND "+col+" IS NOT NULL", key)
				}
				work = true
				return e
			})
			if err != nil && ctx.Err() == nil {
				slog.Warn("Object storage unavailable, retry scheduled", "table", table)
				work = false
				break
			}
		}
		if !work {
			select {
			case <-time.After(12 * time.Second):
			case <-ctx.Done():
				return
			}
		}
	}
}
