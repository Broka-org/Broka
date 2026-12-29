package blog

import (
	"broka/internal/identity"
	"broka/internal/platform"
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

func (a *App) federation() identity.Node {
	return identity.Node{Base: a.Base, Peer: a.Forum, Endpoint: a.Endpoint, Key: a.IdentityKey, DB: a.DB}
}
func authError(err error) {
	switch {
	case errors.Is(err, identity.Unavailable):
		panic(503)
	case errors.Is(err, identity.Denied):
		panic(403)
	case errors.Is(err, identity.Conflict):
		panic(409)
	default:
		must(err)
	}
}
func blogSSO(p *page) {
	p.w.Header().Set("Referrer-Policy", "no-referrer")
	n := p.federation()
	cfg := p.d["Config"].(data)
	check(n.Enabled(cfg), 404)
	p.limit("sso", 40)
	switch p.URL.Path {
	case "/sso/start":
		if p.user > 0 {
			// Linking an existing writer requires a local session AND password.
			p.limit("link", 5)
			check(!p.admin && p.d["Me"].(data)["sso_from"] == nil && p.PostForm.Has("link"), 403)
			u := p.one("SELECT pass FROM blog_people WHERE id=$1 AND NOT disabled AND NOT admin AND NOT sso_managed AND sso_sub IS NULL", p.user)
			check(platform.Verify(p.PostFormValue("password"), u["pass"].(string)), 403)
		} else {
			check(!p.PostForm.Has("link"), 403)
		}
		target, v, e := n.Start(p.Context(), p.user, p.cookie("session"))
		authError(e)
		p.set("bridge", v, 300)
		http.Redirect(p.w, p.Request, target, 303)
	case "/sso/authorize":
		check(cfg["sso_reverse"] == true, 403)
		raw := p.URL.Query().Get("request")
		if p.Method == "POST" {
			raw = p.PostFormValue("request")
		}
		m, e := n.ReadRequest(raw)
		authError(e)
		if p.user == 0 {
			p.redirect("/studio?continue=" + url.QueryEscape(raw))
			return
		}
		u := p.d["Me"].(data)
		check(u["sso_from"] == nil && !p.admin && u["sso_managed"] == false && u["sso_grant"] != "", 403)
		if p.Method == "GET" {
			// Preserve Origin on the local approval POST without referring the signed URL.
			p.w.Header().Set("Referrer-Policy", "strict-origin")
			p.d["RequestToken"], p.d["Peer"] = raw, n.Peer
			p.render("sso", p.l.T("ورود به بروکا فروم", "Sign in to Broka Forum"))
			return
		}
		check(p.PostForm.Has("approve"), 403)
		var target string
		authError(pgx.BeginFunc(p.Context(), p.DB, func(tx pgx.Tx) error {
			var err error
			target, err = n.Issue(p.Context(), tx, m, p.cookie("session"), p.user)
			if err != nil {
				return err
			}
			_, err = tx.Exec(p.Context(), "INSERT INTO blog_audit(uid,action,target) VALUES($1,'sso-forum',$1)", p.user)
			return err
		}))
		http.Redirect(p.w, p.Request, target, 303)
	case "/sso/callback":
		user, e := n.Finish(p.Context(), p.URL.Query(), p.cookie("bridge"), p.user, p.cookie("session"), cfg["sso_profiles"] == true)
		p.set("bridge", "", -1)
		authError(e)
		tok := rnd()
		err := p.signIn(user, tok)
		if errors.Is(err, identity.Conflict) {
			p.d["Collision"] = true
			p.render("login", p.l.T("اتصال حساب موجود", "Link your existing account"))
			return
		}
		authError(err)
		if p.user == 0 {
			p.set("session", tok, 43200)
		}
		p.set("csrf", rnd(), 86400)
		p.redirect("/studio")
	}
}

// An existing account is identified only by a previously approved subject or
// by an explicit password-confirmed link. Never grant a role based on claims.
func (p *page) signIn(u identity.Profile, tok string) error {
	if !platform.ValidName.MatchString(u.Name) {
		return identity.Denied
	}
	ctx := p.Context()
	return pgx.BeginFunc(ctx, p.DB, func(tx pgx.Tx) error {
		var allow, sync bool
		var revoked bool
		if e := tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM blog_sso_revocations WHERE grant_token=$1)", u.Grant).Scan(&revoked); e != nil {
			return e
		}
		if revoked {
			return identity.Denied
		}
		err := tx.QueryRow(ctx, `SELECT sso_provision,sso_profiles FROM blog_settings WHERE sso_enabled AND sso_peer=$1 FOR SHARE`, p.Forum).Scan(&allow, &sync)
		if errors.Is(err, pgx.ErrNoRows) {
			return identity.Denied
		}
		if err != nil {
			return err
		}
		// Serialize first sign-in and account linking for this subject across replicas.
		if _, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,142))", u.Subject); err != nil {
			return err
		}
		var id int64
		var managed, blocked, admin bool
		var peer, grant string
		err = tx.QueryRow(ctx, "SELECT id,sso_managed,disabled,admin,sso_peer,sso_grant FROM blog_people WHERE sso_sub=$1 FOR UPDATE", u.Subject).Scan(&id, &managed, &blocked, &admin, &peer, &grant)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if blocked || admin || id != 0 && peer != p.Forum {
			return identity.Denied
		}
		action := "sso-login"
		switch {
		case p.user != 0:
			if id != 0 {
				return identity.Conflict
			}
			err = tx.QueryRow(ctx, `UPDATE blog_people u SET sso_sub=$1,sso_peer=$2,sso_grant=$3,sso_sync=false
    WHERE id=$4 AND NOT disabled AND NOT admin AND NOT sso_managed AND sso_sub IS NULL AND
    EXISTS(SELECT FROM blog_sessions WHERE uid=u.id AND token=$5 AND sso_from IS NULL AND expires>now()) RETURNING u.id`,
				u.Subject, p.Forum, u.Grant, p.user, hash(p.cookie("session"))).Scan(&id)
			action = "sso-link"
		case id == 0:
			if !allow {
				return identity.Conflict
			}
			err = tx.QueryRow(ctx, `INSERT INTO blog_people(name,email,pass,reader,sso_peer,sso_sub,sso_grant,sso_managed)
    SELECT $1,NULL,'',true,$2,$3,$4,true WHERE NOT EXISTS(SELECT FROM blog_people WHERE lower(name)=lower($1) OR ($5<>'' AND lower(email)=lower($5))) ON CONFLICT DO NOTHING RETURNING id`,
				u.Name, p.Forum, u.Subject, u.Grant, u.Email).Scan(&id)
			action = "sso-reader"
		case grant != u.Grant:
			if !managed {
				return identity.Conflict
			}
			_, err = tx.Exec(ctx, "DELETE FROM blog_sessions WHERE uid=$1 AND sso_from IS NOT NULL", id)
			if err == nil {
				_, err = tx.Exec(ctx, "UPDATE blog_people SET sso_grant=$2 WHERE id=$1", id, u.Grant)
			}
		}
		if errors.Is(err, pgx.ErrNoRows) {
			return identity.Conflict
		}
		if err != nil {
			return err
		}
		if err = applyProfile(ctx, tx, u, sync); err != nil {
			return err
		}
		if p.user == 0 {
			if _, err = tx.Exec(ctx, "DELETE FROM blog_sessions WHERE expires<=now()"); err != nil {
				return err
			}
			_, err = tx.Exec(ctx, "INSERT INTO blog_sessions(token,uid,expires,sso_from) VALUES($1,$2,now()+interval '12 hours',$3::uuid)", hash(tok), id, u.Session)
			if err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, "INSERT INTO blog_audit(uid,action,target) VALUES($1,$2,$1)", id, action)
		return err
	})
}

func (p *page) identityPanel() {
	p.d["PendingRevokes"] = p.one("SELECT count(*) AS total FROM blog_sso_revocations")["total"]
	p.d["IdentityCount"] = p.one("SELECT count(*) AS total FROM blog_people WHERE sso_grant<>''")["total"]
	q := strings.TrimSpace(p.URL.Query().Get("find"))
	p.d["Find"] = q
	cursor := integer(p.URL.Query().Get("before"))
	p.d["IdentityCursor"] = cursor
	links := p.rows(`SELECT id,name,reader,disabled,sso_status,sso_synced,sso_managed FROM blog_people WHERE (sso_sub IS NOT NULL OR reader) AND ($1::text='' OR position(lower($1) in lower(name))>0) AND ($2::bigint=0 OR id<$2) ORDER BY id DESC LIMIT 51`, q, cursor)
	if len(links) > 50 {
		p.d["IdentityNext"] = links[49]["id"]
		links = links[:50]
	}
	p.d["Links"] = links
	p.d["IdentitySaved"] = p.URL.Query().Get("saved") == "identity"
}
func blogIdentityAdmin(p *page) {
	check(p.admin, 403)
	p.limit("identity-admin", 25)
	n := p.federation()
	act := p.PostFormValue("action")
	id := integer(p.PostFormValue("id"))
	switch act {
	case "test":
		p.d["Probe"], p.d["PeerOptions"] = identity.Probe(p.Context(), n)
		studio(p)
		return
	case "save":
		on := p.PostForm.Has("enable")
		check(!on || n.Ready(), 422)
		sync := p.PostForm.Has("profiles")
		ctx := p.Context()
		must(pgx.BeginFunc(ctx, p.DB, func(tx pgx.Tx) error {
			_, e := tx.Exec(ctx, `UPDATE blog_settings SET sso_enabled=$1,sso_peer=$2,sso_reverse=$3,sso_profiles=$4,sso_provision=$5`, on, n.Peer, on && p.PostForm.Has("reverse"), sync, p.PostForm.Has("provision"))
			if e != nil {
				return e
			}
			if _, e = tx.Exec(ctx, `DELETE FROM blog_sso_codes;DELETE FROM blog_sso_flows;DELETE FROM blog_sessions WHERE sso_from IS NOT NULL`); e != nil {
				return e
			}
			_, e = tx.Exec(ctx, `UPDATE blog_people SET sso_due=now(),sso_name=CASE WHEN $1 THEN sso_name ELSE '' END,sso_contact=CASE WHEN $1 THEN sso_contact ELSE '' END WHERE sso_grant<>''`, on && sync)
			return e
		}))
	case "sync":
		check(n.Enabled(p.d["Config"].(data)), 403)
		p.exec("UPDATE blog_people SET sso_due=now() WHERE sso_grant<>'' AND sso_peer=$1", n.Peer)
		p.d["SyncResult"] = p.refreshNow()
		p.exec("INSERT INTO blog_audit(uid,action,target) VALUES($1,'identity-sync',0)", p.user)
		studio(p)
		return
	case "revoke":
		p.unlink(id)
	case "reader", "writer":
		check(p.exec("UPDATE blog_people SET reader=$2 WHERE id=$1 AND NOT admin AND (sso_sub IS NOT NULL OR reader) AND NOT disabled", id, act == "reader") == 1, 403)
		p.exec("DELETE FROM blog_sessions WHERE uid=$1", id)
	case "toggle":
		check(p.exec("UPDATE blog_people SET disabled=NOT disabled WHERE id=$1 AND NOT admin AND (sso_sub IS NOT NULL OR reader)", id) == 1, 403)
		p.exec("DELETE FROM blog_sessions WHERE uid=$1", id)
	default:
		check(false, 422)
	}
	p.exec("INSERT INTO blog_audit(uid,action,target) VALUES($1,$2,$3)", p.user, "identity-"+act, id)
	p.redirect("/studio?saved=identity#identity")
}
func blogIdentityAccount(p *page) {
	check(p.user > 0, 401)
	p.limit("identity-account", 12)
	switch p.PostFormValue("action") {
	case "revoke":
		p.unlink(p.user)
	case "preferences":
		on := p.PostForm.Has("profiles")
		check(p.exec("UPDATE blog_people SET sso_sync=$2,sso_due=now(),sso_name=CASE WHEN $2 THEN sso_name ELSE '' END,sso_contact=CASE WHEN $2 THEN sso_contact ELSE '' END WHERE id=$1 AND sso_grant<>''", p.user, on) == 1, 403)
	default:
		check(false, 422)
	}
	p.redirect("/studio")
}
func (p *page) unlink(id int64) {
	ctx := p.Context()
	var f identity.Profile
	var peer string
	must(pgx.BeginFunc(ctx, p.DB, func(tx pgx.Tx) error {
		e := tx.QueryRow(ctx, "SELECT sso_sub,sso_grant,sso_peer FROM blog_people WHERE id=$1 AND sso_grant<>'' FOR UPDATE", id).Scan(&f.Subject, &f.Grant, &peer)
		if errors.Is(e, pgx.ErrNoRows) {
			panic(404)
		}
		if e != nil {
			return e
		}
		if e = p.federation().QueueUnlink(ctx, tx, f, peer); e != nil {
			return e
		}
		_, e = tx.Exec(ctx, `UPDATE blog_people SET sso_grant='',sso_sub=CASE WHEN sso_managed THEN sso_sub END,sso_status='revoked',sso_name='',sso_due=NULL,sso_contact='' WHERE id=$1`, id)
		if e != nil {
			return e
		}
		if _, e = tx.Exec(ctx, "DELETE FROM blog_sessions WHERE uid=$1 AND sso_from IS NOT NULL", id); e != nil {
			return e
		}
		if _, e = tx.Exec(ctx, "DELETE FROM blog_sso_codes WHERE sid IN(SELECT sso_sid FROM blog_sessions WHERE uid=$1)", id); e != nil {
			return e
		}
		_, e = tx.Exec(ctx, "INSERT INTO blog_audit(uid,action,target) VALUES($1,'sso-unlink',$2)", p.user, id)
		return e
	}))
	if peer == p.Forum {
		p.federation().NotifyUnlink(ctx, f)
	}
	if p.user == id && p.d["Me"].(data)["sso_from"] != nil {
		p.set("session", "", -1)
	}
}

// Sync only consented subjects. No password, role or login address is copied.
// Conflicting bylines stay unchanged. Local account email never changes.
func applyProfile(ctx context.Context, tx pgx.Tx, u identity.Profile, sync bool) error {
	enabled := sync && u.Sync
	if !enabled || !u.Verified {
		u.Email = ""
	}
	pref := platform.Parse(u.Display)
	if enabled && !platform.ValidName.MatchString(u.Name) {
		return identity.Denied
	}
	_, err := tx.Exec(ctx, `WITH profile AS (
   SELECT id, $3::boolean AND sso_sync AS apply,
   EXISTS(SELECT 1 FROM blog_people v WHERE lower(v.name)=lower($4) AND v.id<>b.id) AS taken
   FROM blog_people b WHERE sso_sub=$1 AND sso_grant=$2)
 UPDATE blog_people p SET
   name=CASE WHEN profile.apply AND NOT profile.taken THEN $4 ELSE p.name END,
   sso_name=CASE WHEN profile.apply THEN $4 ELSE '' END,
   sso_contact=CASE WHEN profile.apply THEN $5 ELSE '' END,
   display=CASE WHEN profile.apply THEN $6 ELSE p.display END,
   sso_synced=now(),sso_attempt=0,sso_due=now()+interval '2 minutes',
   sso_status=CASE WHEN NOT profile.apply THEN 'local' WHEN profile.taken THEN 'conflict' ELSE 'ok' END
 FROM profile WHERE p.id=profile.id AND p.sso_grant=$2`, u.Subject, u.Grant, enabled, u.Name, u.Email, pref.JSON())
	return err
}
func (p *page) refreshNow() string {
	_, err := p.SyncAccounts(p.Context())
	if err != nil {
		return "error"
	}
	return "ok"
}

func (a *App) SyncAccounts(ctx context.Context) (int, error) {
	n := a.federation()
	if !n.Ready() {
		return 0, nil
	}
	rows, err := a.DB.Query(ctx, `WITH due AS (
  SELECT id FROM blog_people WHERE sso_due<=now() AND sso_peer=$1 AND sso_grant<>'' AND NOT disabled AND
  EXISTS(SELECT FROM blog_settings WHERE sso_enabled AND sso_peer=$1)
  ORDER BY sso_due,id LIMIT 50 FOR UPDATE SKIP LOCKED)
 UPDATE blog_people p SET sso_due=now()+interval '45 seconds' FROM due WHERE p.id=due.id RETURNING p.sso_sub,p.sso_grant,p.sso_due,p.sso_sync AND (SELECT sso_profiles FROM blog_settings)`, n.Peer)
	if err != nil {
		return 0, err
	}
	var batch []identity.Profile
	var lease time.Time
	for rows.Next() {
		var u identity.Profile
		if err = rows.Scan(&u.Subject, &u.Grant, &lease, &u.Sync); err != nil {
			rows.Close()
			return 0, err
		}
		batch = append(batch, u)
	}
	rows.Close()
	if rows.Err() != nil || len(batch) == 0 {
		return 0, rows.Err()
	}
	msg, remoteErr := n.Call(ctx, identity.Message{Action: "profiles", Batch: batch})
	byID := map[string]identity.Profile{}
	for _, u := range msg.Batch {
		byID[u.Subject] = u
	}
	err = pgx.BeginFunc(ctx, a.DB, func(tx pgx.Tx) error {
		var profiles bool
		e := tx.QueryRow(ctx, "SELECT sso_profiles FROM blog_settings WHERE sso_enabled AND sso_peer=$1 FOR SHARE", n.Peer).Scan(&profiles)
		if e != nil {
			return e
		}
		for _, u := range batch {
			var id int64
			e = tx.QueryRow(ctx, "SELECT id FROM blog_people WHERE sso_sub=$1 AND sso_grant=$2 AND sso_due=$3 AND NOT disabled FOR UPDATE", u.Subject, u.Grant, lease).Scan(&id)
			if errors.Is(e, pgx.ErrNoRows) {
				continue
			}
			if e != nil {
				return e
			}
			r, ok := byID[u.Subject]
			switch {
			case remoteErr != nil:
				_, e = tx.Exec(ctx, `UPDATE blog_people SET sso_attempt=least(12,sso_attempt+1),sso_status='retry',sso_due=now()+least(3600,20*power(2,least(sso_attempt,8)))*interval '1 second' WHERE id=$1`, id)
			case !ok || r.Grant != u.Grant:
				_, e = tx.Exec(ctx, `WITH blocked AS (UPDATE blog_people SET sso_status='inactive',sso_name='',sso_contact='',sso_due=now()+interval '5 minutes' WHERE id=$1)
    DELETE FROM blog_sessions WHERE uid=$1 AND sso_from IS NOT NULL`, id)
			default:
				e = applyProfile(ctx, tx, r, profiles)
			}
			if e != nil {
				return e
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return len(batch), remoteErr
}
