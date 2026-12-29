package forum

import (
	"broka/internal/platform"
	"fmt"
	"net/url"
	"strings"
)

var validName = platform.ValidName

func Hash(p string) string          { return platform.Hash(p) }
func verify(p, h string) bool       { return platform.Verify(p, h) }
func ValidPassword(p string) bool   { return platform.ValidPassword(p) }
func ValidAccount(n, e string) bool { return platform.ValidAccount(n, e) }
func (r *request) session(uid int64) string {
	tok := random()
	r.exec("DELETE FROM sessions WHERE token=$1", digest(r.cookie("session")))
	r.exec("INSERT INTO sessions(token,uid,expires,agent) VALUES($1,$2,now()+interval '30 days',$3)", digest(tok), uid, clip(r.UserAgent(), 160))
	r.event(uid, "login")
	return tok
}
func (r *request) welcome(tok string) {
	if tok == "" {
		r.redirect("/challenge?next=" + url.QueryEscape(local(r.PostFormValue("next"))))
		return
	}
	r.set("session", tok, 86400*30)
	r.set("csrf", random(), 86400*30)
	r.redirect(local(r.PostFormValue("next")))
}
func authPage(r *request) {
	r.data["NextURL"] = local(r.URL.Query().Get("next"))
	if r.URL.Path == "/login" {
		r.render("login", r.tr("ورود به بروکا", "Sign in"))
	} else {
		r.render("register", r.tr("عضویت در بروکا", "Join Broka"))
	}
}
func register(r *request) {
	r.limit("register", 6)
	if !r.data["Config"].(M)["signup"].(bool) {
		denied()
	}
	name, email, pass := r.val("name", 2, 40), strings.ToLower(r.val("email", 4, 254)), r.PostFormValue("password")
	if !ValidAccount(name, email) || !ValidPassword(pass) {
		invalid()
	}
	r.filterText(name)
	if answer := r.data["Config"].(M)["answer"].(string); answer != "" && !strings.EqualFold(answer, r.val("answer", 0, 80)) {
		fail(422, "پاسخ پرسش عضویت درست نیست.", "Incorrect registration answer.")
	}
	hashed := Hash(pass)
	var tok string
	r.tx(func() {
		id := r.id("INSERT INTO users(name,email,pass) VALUES($1,$2,$3) RETURNING id", name, email, hashed)
		tok = r.session(id)
	})
	r.welcome(tok)
}
func login(r *request) {
	r.limit("login", 12)
	r.throttle(fmt.Sprintf("account:%x", digest(strings.ToLower(r.val("email", 3, 254)))), 15)
	u := r.rows("SELECT id,pass,banned FROM users WHERE lower(email)=lower($1) AND pass IS NOT NULL", r.val("email", 3, 254))
	pass := ""
	if len(u) > 0 {
		pass = u[0]["pass"].(string)
	}
	if !verify(r.PostFormValue("password"), pass) || u[0]["banned"].(bool) {
		fail(401, "ایمیل یا گذرواژه درست نیست یا دسترسی بسته شده است.", "Invalid credentials or disabled account.")
	}
	var tok string
	r.tx(func() {
		tok = r.beginLogin(r.id("SELECT id FROM users WHERE id=$1 AND pass=$2 AND NOT banned FOR UPDATE", u[0]["id"], pass))
	})
	r.welcome(tok)
}
func logout(r *request) {
	both := r.flag("both")
	ok := !both || r.federation().EndBoth(r.Context, r.cookie("session"))
	r.exec("DELETE FROM sessions WHERE token=$1", digest(r.cookie("session")))
	r.set("session", "", -1)
	r.set("csrf", random(), 86400*30)
	if !ok {
		r.redirect("/login?logout=local")
		return
	}
	r.redirect("/")
}
func language(r *request) {
	lang := r.PostFormValue("lang")
	if platform.Packs[lang].Code == "" {
		invalid()
	}
	d := r.data["Custom"].(platform.Display)
	d.Code = lang
	r.saveDisplay(d)
	r.redirect(local(r.PostFormValue("backLanguage")))
}
func account(r *request) {
	r.require()
	r.fields(r.uid, true)
	r.data["Account"] = r.one("SELECT name,email,bio,avatar,website,private_profile,EXISTS(SELECT FROM digest_preferences WHERE uid=$1) AS weekly,signature,auto_watch,mention_alerts,allow_dm,(SELECT count(*) FROM sessions WHERE uid=$1 AND expires>now()) AS devices FROM users WHERE id=$1", r.uid)
	r.render("account", r.tr("حساب کاربری", "My account"))
}
func updateProfile(r *request) {
	r.writable()
	name := r.val("name", 2, 40)
	if !validName.MatchString(name) {
		invalid()
	}
	av := num(r.PostFormValue("avatar"))
	pictures := upload(r)
	if len(pictures) > 1 || len(pictures) == 1 && len(pictures[0]) > 512<<10 {
		invalid()
	}
	bio := r.val("bio", 0, 500)
	r.filterText(name + " " + bio)
	r.tx(func() {
		old := r.id("SELECT avatar FROM users WHERE id=$1 FOR UPDATE", r.uid)
		if len(pictures) == 1 {
			r.exec("DELETE FROM portraits WHERE uid=$1", r.uid)
			av = r.id("INSERT INTO portraits(uid,picture) VALUES($1,$2) RETURNING id", r.uid, pictures[0])
		} else if av <= 14 {
			r.exec("DELETE FROM portraits WHERE uid=$1", r.uid)
		} else if av != old {
			invalid()
		}
		r.exec("UPDATE users SET name=$2,bio=$3,avatar=$4 WHERE id=$1", r.uid, name, bio, av)
	})
	r.redirect("/account?ok=1")
}
func password(r *request) {
	r.require()
	r.limit("password", 6)
	old := r.one("SELECT pass FROM users WHERE id=$1", r.uid)["pass"].(string)
	next := r.PostFormValue("password")
	if !verify(r.PostFormValue("old"), old) || !ValidPassword(next) {
		invalid()
	}
	hash := Hash(next)
	r.tx(func() {
		if r.exec("UPDATE users SET pass=$2 WHERE id=$1 AND pass=$3", r.uid, hash, old) == 0 {
			denied()
		}
		r.exec("DELETE FROM challenges WHERE uid=$1", r.uid)
		r.exec("DELETE FROM resets WHERE uid=$1", r.uid)
		r.event(r.uid, "password")
		r.exec("DELETE FROM sessions WHERE uid=$1 AND token<>$2", r.uid, digest(r.cookie("session")))
	})
	r.redirect("/account?ok=1")
}
func notifications(r *request) {
	r.require()
	r.data["Items"] = r.rows(`SELECT n.*,u.name,u.avatar,t.title FROM notices n JOIN users u ON u.id=n.actor JOIN topics t ON t.id=n.tid JOIN categories c ON c.id=t.cid WHERE n.uid=$1 AND c.id=ANY($2::bigint[]) AND NOT t.hidden ORDER BY n.id DESC LIMIT 100`, r.uid, r.scope)
	r.render("notifications", r.tr("اعلان‌ها", "Notifications"))
}
func read(r *request) {
	r.require()
	r.exec("UPDATE notices SET unread=false WHERE uid=$1", r.uid)
	r.exec("UPDATE mail SET unread=false WHERE recipient=$1", r.uid)
	r.back()
}
func messages(r *request) {
	r.require()
	to := num(r.URL.Query().Get("to"))
	if to > 0 {
		r.data["To"] = r.one("SELECT id,name FROM users WHERE id=$1 AND NOT banned AND listed", to)
	}
	r.data["Items"] = r.messagePage(r.rows(`SELECT m.*,'dm:'||least(m.sender,m.recipient)||':'||greatest(m.sender,m.recipient) AS scope,u.name,u.avatar,u.id AS other FROM mail m JOIN users u ON u.id=CASE WHEN sender=$1 THEN recipient ELSE sender END WHERE (sender=$1 OR recipient=$1) AND ($2::bigint=0 OR u.id=$2) AND m.id<$3 ORDER BY m.id DESC LIMIT 51`, r.uid, to, r.messageCursor()))
	r.render("messages", r.tr("پیام‌های خصوصی", "Private messages"))
}
func sendMail(r *request) {
	r.writable()
	r.limit("mail", 10)
	to := num(r.PostFormValue("to"))
	if to == r.uid {
		invalid()
	}
	r.tx(func() {
		body := r.sealed("dm", to, 5000)
		r.exec("INSERT INTO mail(sender,recipient,body,sealed) VALUES($1,$2,$3,true)", r.uid, to, body)
	})
	r.redirect(fmt.Sprintf("/messages?to=%d", to))
}

func portrait(r *request) {
	p := r.one("SELECT picture FROM portraits v JOIN users u ON u.id=v.uid WHERE v.id=$1 AND u.listed AND NOT u.banned AND (u.id=$2 OR (NOT u.private_profile AND (NOT u.photo_members OR $2>0) AND (NOT u.profile_members OR $2>0) AND NOT EXISTS(SELECT FROM relations WHERE kind='ignore' AND ((uid=u.id AND other=$2) OR (uid=$2 AND other=u.id)))))", r.pathID(), r.uid)
	r.w.Header().Set("Content-Type", "image/jpeg")
	r.w.Write(p["picture"].([]byte))
}
