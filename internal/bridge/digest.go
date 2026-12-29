package bridge

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

func (w *Worker) digestLoop(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			for range 20 {
				ok, err := w.digestOne(ctx)
				if err != nil {
					if ctx.Err() == nil {
						slog.Error("weekly summary not delivered")
					}
					break
				}
				if !ok {
					break
				}
			}
		}
	}
}

// Claim only an explicit subscription with a confirmed address. No private posts,
// messages, message bodies, or personalized search terms leave the site.
func (w *Worker) digestOne(ctx context.Context) (bool, error) {
	var uid int64
	var email string
	var english bool
	var lease time.Time
	var failures int
	e := w.db.QueryRow(ctx, `WITH target AS (
 SELECT d.uid,u.email FROM digest_preferences d JOIN users u ON u.id=d.uid
 WHERE d.due<=now() AND u.verified AND NOT u.banned AND u.email IS NOT NULL
 ORDER BY d.due FOR UPDATE OF d SKIP LOCKED LIMIT 1)
 UPDATE digest_preferences d SET due=now()+interval '10 minutes' FROM target
 WHERE d.uid=target.uid RETURNING d.uid,target.email,d.english,d.due,d.failures`).Scan(&uid, &email, &english, &lease, &failures)
	if errors.Is(e, pgx.ErrNoRows) {
		return false, nil
	}
	if e != nil {
		return false, e
	}
	rows, e := w.db.Query(ctx, `SELECT t.id,t.title FROM topics t JOIN public_categories c ON c.id=t.cid
 WHERE NOT t.hidden AND t.active>now()-interval '7 days' AND NOT EXISTS (
 SELECT FROM relations WHERE uid=$1 AND other=t.uid AND kind='ignore')
 ORDER BY t.featured DESC,t.replies DESC,t.active DESC,t.id DESC LIMIT 5`, uid)
	if e != nil {
		return true, e
	}
	var b strings.Builder
	for rows.Next() {
		var tid int64
		var title string
		if e = rows.Scan(&tid, &title); e != nil {
			rows.Close()
			return true, e
		}
		fmt.Fprintf(&b, "%s\r\n%s/t/%d\r\n\r\n", strings.Join(strings.Fields(title), " "), w.base, tid)
	}
	if e = rows.Err(); e != nil {
		return true, e
	}
	if b.Len() > 0 {
		heading, footer := "خلاصهٔ هفتگی انجمن بروکا", "لغو یا تغییر تنظیمات این ایمیل"
		if english {
			heading, footer = "Broka weekly highlights", "Unsubscribe or change your email preferences"
		}
		var eligible bool
		e = w.db.QueryRow(ctx, "SELECT EXISTS(SELECT FROM digest_preferences d JOIN users u ON u.id=d.uid WHERE d.uid=$1 AND d.due=$2 AND u.email=$3 AND u.verified AND NOT u.banned)", uid, lease, email).Scan(&eligible)
		if e != nil || !eligible {
			return true, e
		}
		if e = w.Digest(ctx, email, heading+"\r\n\r\n"+b.String()+footer+"\r\n"+w.base+"/account#weekly\r\n"); e != nil {
			_, err := w.db.Exec(ctx, "UPDATE digest_preferences SET failures=$3,due=now()+CASE WHEN $3::int>=3 THEN interval '7 days' ELSE interval '1 hour' END WHERE uid=$1 AND due=$2", uid, lease, (failures%3)+1)
			return true, errors.Join(e, err)
		}
	}
	_, e = w.db.Exec(ctx, "UPDATE digest_preferences SET failures=0,due=now()+interval '7 days' WHERE uid=$1 AND due=$2", uid, lease)
	return true, e
}
