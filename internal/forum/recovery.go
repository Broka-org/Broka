package forum

import (
	"context"
	"log/slog"
	"time"
)

type Mailer func(context.Context, string, string) error

func recoverPage(r *request) {
	if r.Mailer == nil {
		missing()
	}
	r.data["Sent"] = r.URL.Query().Get("sent") == "1"
	r.render("recover", r.tr("بازیابی گذرواژه", "Recover account"))
}
func forgot(r *request) {
	if r.Mailer == nil {
		missing()
	}
	r.limit("forgot", 4)
	email := r.val("email", 4, 254)
	token := random()
	// Always return the same response, even for an unknown or throttled mailbox.

	users := r.rows(`INSERT INTO resets(uid,token,expires)
 SELECT id,$2,now()+interval '15 minutes' FROM users WHERE lower(email)=lower($1) AND pass IS NOT NULL AND NOT banned AND role<>'bot'
 ON CONFLICT(uid) DO UPDATE SET token=excluded.token,expires=excluded.expires WHERE resets.expires<now()+interval '14 minutes'
 RETURNING (SELECT email FROM users WHERE id=resets.uid) AS email`, email, digest(token))
	if len(users) > 0 {

		select {
		case asyncMail <- struct{}{}:
			go func(send Mailer, address, link string) {
				defer func() { <-asyncMail }()
				ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
				defer cancel()
				if err := send(ctx, address, link); err != nil {
					slog.Error("recovery email failed")
				}
			}(r.Mailer, users[0]["email"].(string), r.Base+"/recover#"+token)
		default:
			slog.Warn("recovery mail queue busy")
		}
	}
	r.redirect("/recover?sent=1")
}

var asyncMail = make(chan struct{}, 16)

func resetPassword(r *request) {
	if r.Mailer == nil {
		missing()
	}
	r.limit("reset", 8)
	token := r.val("token", 43, 43)
	pass := r.PostFormValue("password")
	if !ValidPassword(pass) {
		invalid()
	}
	r.tx(func() {
		rows := r.rows("DELETE FROM resets WHERE token=$1 AND expires>now() RETURNING uid", digest(token))
		if len(rows) != 1 {
			fail(422, "پیوند بازیابی منقضی یا نامعتبر است.", "Invalid or expired reset link.")
		}
		id := rows[0]["uid"]
		if r.exec("UPDATE users SET pass=$2 WHERE id=$1 AND NOT banned", id, Hash(pass)) != 1 {
			denied()
		}
		r.exec("DELETE FROM sessions WHERE uid=$1", id)
		r.exec("DELETE FROM challenges WHERE uid=$1", id)
	})
	r.set("session", "", -1)
	r.redirect("/login")
}
