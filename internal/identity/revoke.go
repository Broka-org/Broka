package identity

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
)

// QueueUnlink runs in the same transaction that removes local access. Only the
// old grant can be revoked. Never retarget it after a change of peer.
func (n Node) QueueUnlink(ctx context.Context, tx pgx.Tx, p Profile, peer string) error {
	_, err := tx.Exec(ctx, n.sql("INSERT INTO @revocations(subject,grant_token,peer) VALUES($1,$2,$3) ON CONFLICT DO NOTHING"), p.Subject, p.Grant, peer)
	return err
}

func (n Node) NotifyUnlink(ctx context.Context, p Profile) error {
	if _, err := n.Call(ctx, Message{Action: "unlink", Profile: p}); err != nil {
		return err
	}
	_, err := n.DB.Exec(ctx, n.sql("DELETE FROM @revocations WHERE grant_token=$1 AND peer=$2"), p.Grant, n.Peer)
	return err
}

// A lease is committed before network I/O. Multiple replicas can safely drain
// the same queue. An acknowledged but interrupted delivery is idempotent.
func (n Node) RetryUnlinks(ctx context.Context) error {
	if !n.Ready() {
		return nil
	}
	for range 20 {
		var p Profile
		err := n.DB.QueryRow(ctx, n.sql(`WITH task AS (
  SELECT grant_token FROM @revocations WHERE peer=$1 AND due<=now()
  ORDER BY due LIMIT 1 FOR UPDATE SKIP LOCKED)
 UPDATE @revocations r SET attempt=least(10,attempt+1),
 due=now()+least(3600,30*power(2,attempt))*interval '1 second'
 FROM task WHERE r.grant_token=task.grant_token RETURNING r.subject,r.grant_token`), n.Peer).Scan(&p.Subject, &p.Grant)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if err = n.NotifyUnlink(ctx, p); err != nil {
			return err
		}
	}
	return nil
}

func (n Node) RunRevocations(ctx context.Context) {
	if !n.Ready() {
		return
	}
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := n.RetryUnlinks(ctx); err != nil && ctx.Err() == nil {
				slog.Warn("account disconnect queued for retry", "forum", n.Forum)
			}
		}
	}
}

// The recipient also invalidates any unredeemed codes and pending MFA prompt.
// A repeated notification for an old grant must never touch a newer link.
func (n Node) acceptUnlink(ctx context.Context, p Profile) error {
	return pgx.BeginFunc(ctx, n.DB, func(tx pgx.Tx) error {
		var id int64
		update := `UPDATE users SET sso_grant='',sso_reverse=false,sso_peer=''`
		if !n.Forum {
			update = `UPDATE blog_people SET sso_grant='',sso_sub=CASE WHEN sso_managed THEN sso_sub END,sso_due=NULL,sso_name='',sso_contact='',sso_status='revoked'`
		}
		err := tx.QueryRow(ctx, update+" WHERE sso_sub=$1 AND sso_grant=$2 AND sso_peer=$3 RETURNING id", p.Subject, p.Grant, n.Peer).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, n.sql("DELETE FROM @codes WHERE sid IN(SELECT sso_sid FROM @sessions WHERE uid=$1)"), id); err != nil {
			return err
		}
		if n.Forum {
			if _, err = tx.Exec(ctx, "DELETE FROM challenges WHERE uid=$1 AND sso_from IS NOT NULL", id); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, n.sql("DELETE FROM @sessions WHERE uid=$1 AND sso_from IS NOT NULL"), id)
		return err
	})
}
