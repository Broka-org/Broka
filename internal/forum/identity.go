package forum

import (
	"broka/internal/identity"
	"context"
	"errors"
	"net/url"

	"github.com/jackc/pgx/v5"
)

func (a *App) RunIdentity(ctx context.Context) { a.federation().RunRevocations(ctx) }
func (a *App) federation() identity.Node {
	return identity.Node{DB: a.DB, Forum: true, Base: a.Base, Peer: a.BlogURL, Endpoint: a.BlogEndpoint, Key: a.IdentityKey}
}
func (r *request) ssoError(err error) {
	if errors.Is(err, identity.Unavailable) {
		fail(503, "بلاگ در دسترس نیست. ورود محلی همچنان فعال است.", "Blog is unavailable. Local sign-in still works.")
	}
	if errors.Is(err, identity.Denied) {
		fail(403, "اجازهٔ اتصال ندارید یا درخواست منقضی شده است. دوباره وارد شوید.", "Access denied or request expired. Start a new sign-in.")
	}
	check(err)
}

// The Forum owns the stable subject. Consent creates a new revocable grant.
// Local account credentials and role are never part of the exchange.
func forumSSO(r *request) {
	r.w.Header().Set("Referrer-Policy", "no-referrer")
	n := r.federation()
	cfg := r.data["Config"].(M)
	if !n.Enabled(cfg) {
		missing()
	}
	r.limit("sso", 30)
	switch r.URL.Path {
	case "/sso/start":
		if r.uid != 0 || cfg["sso_reverse"] != true {
			denied()
		}
		target, v, e := n.Start(r.Context, 0, "")
		r.ssoError(e)
		r.set("bridge", v, 300)
		r.redirect(target)
	case "/sso/authorize":
		raw := r.URL.Query().Get("request")
		if r.Method == "POST" {
			raw = r.PostFormValue("request")
		}
		m, e := n.ReadRequest(raw)
		r.ssoError(e)
		if r.uid == 0 {
			r.redirect("/login?next=" + url.QueryEscape("/sso/authorize?request="+raw))
			return
		}
		me := r.data["Me"].(M)
		if me["sso_from"] != nil || me["role"] == "bot" {
			denied()
		}
		if cfg["sso_verified"] == true && me["verified"] != true {
			fail(403, "ابتدا از صفحهٔ امنیت، ایمیلتان را تأیید کنید.", "Verify your email on the security page first.")
		}
		if r.Method == "GET" {
			// Preserve Origin on the local approval POST without referring the signed URL.
			r.w.Header().Set("Referrer-Policy", "strict-origin")
			r.data["RequestToken"] = raw
			r.data["Linking"] = m.Link
			r.data["Peer"] = n.Peer
			r.data["ForumIssuer"] = true
			r.data["Share"] = cfg["sso_profiles"] == true && me["sso_sync"] == true
			r.render("sso", r.tr("ورود به بروکا بلاگ", "Sign in to Broka Blog"))
			return
		}
		if !r.flag("approve") {
			denied()
		}
		var to string
		r.tx(func() {
			r.id(`UPDATE users SET sso_sub=coalesce(sso_sub,$2),
   sso_grant=CASE WHEN sso_grant='' OR sso_peer<>$3 THEN $4 ELSE sso_grant END,
   sso_reverse=sso_reverse AND sso_peer=$3,sso_peer=$3,sso_sync=$5 WHERE id=$1 AND NOT banned RETURNING id`, r.uid, identity.Nonce(), n.Peer, identity.Nonce(), cfg["sso_profiles"] == true && r.flag("profiles"))
			var err error
			to, err = n.Issue(r.Context, r.db.(pgx.Tx), m, r.cookie("session"), r.uid)
			r.ssoError(err)
			r.event(r.uid, "sso-blog")
		})
		r.redirect(to)
	case "/sso/callback":
		if r.uid != 0 || cfg["sso_reverse"] != true {
			denied()
		}
		p, e := n.Finish(r.Context, r.URL.Query(), r.cookie("bridge"), 0, "", false)
		r.set("bridge", "", -1)
		r.ssoError(e)
		var tok string
		r.tx(func() {
			u := r.rows(`SELECT u.id FROM users u CROSS JOIN config c WHERE c.sso_enabled AND c.sso_reverse AND c.sso_peer=$1
   AND u.sso_peer=$1 AND u.sso_sub=$2 AND u.sso_grant=$3 AND u.sso_reverse AND NOT u.banned AND u.role='member'
   AND (NOT c.sso_verified OR u.verified) FOR UPDATE OF u FOR SHARE OF c`, n.Peer, p.Subject, p.Grant)
			if len(u) != 1 {
				denied()
			}
			id := u[0]["id"].(int64)
			if r.id("SELECT count(*) FROM factors WHERE uid=$1 AND enabled", id) > 0 {
				challenge := random()
				r.exec("INSERT INTO challenges(token,uid,expires,sso_from,sso_grant) VALUES($1,$2,now()+interval '5 minutes',$3::uuid,$4)", digest(challenge), id, p.Session, p.Grant)
				r.set("challenge", challenge, 300)
			} else {
				tok = r.session(id)
				r.markSSO(tok, p.Session)
			}
		})
		r.welcome(tok)
	}
}
func (r *request) markSSO(token, source string) {
	r.exec(`UPDATE sessions SET sso_from=$2::uuid,expires=now()+interval '12 hours' WHERE token=$1`, digest(token), source)
}
func (r *request) identityInfo() {
	cfg := r.data["Config"].(M)
	f := r.federation()
	r.data["LocalOnly"] = r.URL.Query().Get("logout") == "local"
	r.data["SSOReady"] = f.Ready()
	r.data["SSO"] = f.Enabled(cfg)
	r.data["Peer"] = f.Peer
	r.data["HasIdentity"] = r.uid != 0 && r.data["Me"].(M)["sso_grant"] != ""
}
func forumSSOAdmin(r *request) {
	r.adminOnly()
	r.limit("sso-settings", 15)
	f := r.federation()
	switch r.PostFormValue("action") {
	case "test":
		r.data["Probe"], r.data["PeerOptions"] = identity.Probe(r.Context, f)
		r.URL.RawQuery = "section=studio"
		admin(r)
		return
	case "save":
		enable := r.flag("enable")
		if enable && !f.Ready() {
			invalid()
		}
		r.tx(func() {
			r.exec("UPDATE config SET sso_enabled=$1,sso_peer=$2,sso_profiles=$3,sso_reverse=$4,sso_verified=$5", enable, f.Peer, r.flag("profiles"), r.flag("reverse") && enable, r.flag("verified"))
			r.exec("DELETE FROM forum_sso_flows")
			r.exec("DELETE FROM forum_sso_codes")
			r.exec("DELETE FROM challenges WHERE sso_from IS NOT NULL")
			r.exec("DELETE FROM sessions WHERE sso_from IS NOT NULL")
			r.audit("identity-settings", 0)
		})
	case "revoke":
		r.revokeIdentity(num(r.PostFormValue("id")))
	default:
		invalid()
	}
	r.redirect("/admin?section=studio&saved=identity#identity")
}
func (r *request) revokeIdentity(id int64) {
	var p identity.Profile
	r.tx(func() {
		v := r.one("SELECT sso_sub,sso_grant,sso_peer FROM users WHERE id=$1 AND sso_grant<>'' FOR UPDATE", id)
		previous := identity.Profile{Subject: v["sso_sub"].(string), Grant: v["sso_grant"].(string)}
		check(r.federation().QueueUnlink(r.Context, r.db.(pgx.Tx), previous, v["sso_peer"].(string)))
		if v["sso_peer"] == r.BlogURL {
			p = previous
		}
		r.exec("UPDATE users SET sso_grant='',sso_reverse=false,sso_peer='' WHERE id=$1", id)
		r.exec("DELETE FROM sessions WHERE uid=$1 AND sso_from IS NOT NULL", id)
		r.exec("DELETE FROM challenges WHERE uid=$1 AND sso_from IS NOT NULL", id)
		r.exec("DELETE FROM forum_sso_codes WHERE sid IN(SELECT sso_sid FROM sessions WHERE uid=$1)", id)
		if r.admin {
			r.audit("identity-revoke", id)
		}
		r.event(id, "identity-revoke")
	})
	if p.Grant != "" {
		r.federation().NotifyUnlink(r.Context, p)
	}
}
func forumIdentityAccount(r *request) {
	r.require()
	r.limit("sso-preferences", 8)
	action := r.PostFormValue("action")
	if action == "revoke" {
		r.revokeIdentity(r.uid)
		r.redirect("/security")
		return
	}
	if action != "preferences" || !r.federation().Enabled(r.data["Config"].(M)) {
		denied()
	}
	me := r.data["Me"].(M)
	if me["sso_from"] != nil {
		denied()
	}
	reverse := r.flag("reverse")
	enabling := reverse && me["sso_reverse"] != true
	if enabling {
		if me["role"] != "member" || me["sso_grant"] == "" || r.data["Config"].(M)["sso_reverse"] != true {
			denied()
		}
		response, err := r.federation().Call(r.Context, identity.Message{Action: "linked", Profile: identity.Profile{Subject: me["sso_sub"].(string), Grant: me["sso_grant"].(string)}})
		r.ssoError(err)
		if !response.Enabled {
			fail(403, "ابتدا یک حساب دارای گذرواژهٔ مستقل بلاگ را متصل کنید و ورود برگشتی را در هر دو پنل فعال کنید.", "Link a local Blog account and enable reverse sign-in in both panels first.")
		}
	}
	r.tx(func() {
		if enabling {
			r.proof()
			if r.id("SELECT count(*) FROM factors WHERE uid=$1 AND enabled", r.uid) > 0 {
				r.verifyFactor(r.uid, false)
			}
		}
		if !reverse {
			r.exec("DELETE FROM sessions WHERE uid=$1 AND sso_from IS NOT NULL", r.uid)
			r.exec("DELETE FROM challenges WHERE uid=$1 AND sso_from IS NOT NULL", r.uid)
		}
		if r.exec("UPDATE users SET sso_reverse=$2,sso_sync=$3 WHERE id=$1 AND sso_grant=$4 AND (NOT $2 OR role='member' AND sso_grant<>'' AND sso_peer=$5)", r.uid, reverse, r.flag("profiles"), me["sso_grant"], r.BlogURL) != 1 {
			denied()
		}
		r.event(r.uid, "identity-settings")
	})
	r.redirect("/security")
}
func (r *request) identityPanel() {
	r.identityInfo()
	r.data["PendingRevokes"] = r.id("SELECT count(*) FROM forum_sso_revocations")
	r.data["IdentityCount"] = r.id("SELECT count(*) FROM users WHERE sso_grant<>''")
	q := r.URL.Query().Get("find")
	r.data["Find"] = q
	cursor := num(r.URL.Query().Get("before"))
	r.data["IdentityCursor"] = cursor
	links := r.rows(`SELECT id,name,banned AS disabled,sso_reverse FROM users WHERE sso_grant<>'' AND ($1::text='' OR position(lower($1) in lower(name))>0) AND ($2::bigint=0 OR id<$2) ORDER BY id DESC LIMIT 51`, q, cursor)
	if len(links) > 50 {
		r.data["IdentityNext"] = links[49]["id"]
		links = links[:50]
	}
	r.data["Links"] = links
	r.data["IdentitySaved"] = r.URL.Query().Get("saved") == "identity"
}
