package identity

import (
	"context"
	"errors"
	"net/url"
	"strings"

	"github.com/jackc/pgx/v5"
	"golang.org/x/oauth2"
)

// Table names are constants. No part of an identifier comes from a request.
// Keep each installation's flow tables local, even in a shared database.
var forumSQL = strings.NewReplacer("@revocations", "forum_sso_revocations", "@codes", "forum_sso_codes", "@flows", "forum_sso_flows", "@sessions", "sessions", "@users", "users", "@config", "config")
var blogSQL = strings.NewReplacer("@revocations", "blog_sso_revocations", "@codes", "blog_sso_codes", "@flows", "blog_sso_flows", "@sessions", "blog_sessions", "@users", "blog_people", "@config", "blog_settings")

func (n Node) sql(q string) string {
	if n.Forum {
		return forumSQL.Replace(q)
	}
	return blogSQL.Replace(q)
}

func (n Node) Start(ctx context.Context, uid int64, token string) (location, verifier string, err error) {
	if !n.Ready() || n.Forum && uid != 0 {
		return "", "", Denied
	}
	state := Nonce()
	verifier = oauth2.GenerateVerifier()
	challenge := oauth2.S256ChallengeFromVerifier(verifier)
	var local any
	if uid != 0 {
		local = Hash(token)
	}
	_, err = n.DB.Exec(ctx, n.sql(`WITH cleanup AS (DELETE FROM @flows WHERE expires<=now())
 INSERT INTO @flows(state,challenge,uid,local_token) VALUES($1,$2,nullif($3::bigint,0),$4)`), Hash(state), challenge, uid, local)
	if err != nil {
		return "", "", err
	}
	msg := Message{Action: "authorize", State: state, Challenge: challenge, Link: uid > 0}
	return n.Peer + "/sso/authorize?request=" + n.seal("authorize", Nonce(), msg), verifier, nil
}
func (n Node) ReadRequest(v string) (Message, error) {
	if len(v) > 4096 {
		return Message{}, Denied
	}
	e, err := n.open("authorize", v)
	m := e.Message
	if err != nil || m.Action != "authorize" || !opaque(m.Challenge) || !opaque(m.State) || (!n.Forum && m.Link) {
		return Message{}, Denied
	}
	return m, nil
}

// Issue only after a local session, CSRF and consent have all been checked.
func (n Node) Issue(ctx context.Context, tx pgx.Tx, m Message, token string, uid int64) (string, error) {
	code := Nonce()
	q := n.sql(`WITH cleanup AS (DELETE FROM @codes WHERE expires<=now())
 INSERT INTO @codes(code,state,challenge,sid,grant_token)
 SELECT $1,$2,$3,s.sso_sid,u.sso_grant FROM @sessions s JOIN @users u ON s.uid=u.id CROSS JOIN @config c
 WHERE s.uid=$4 AND s.token=$5 AND s.expires>now() AND s.sso_from IS NULL
 AND c.sso_enabled AND c.sso_peer=$6 AND u.sso_peer=$6 AND u.sso_grant<>'' AND `) + n.allowed() + " ON CONFLICT DO NOTHING"
	x, e := tx.Exec(ctx, q, Hash(code), Hash(m.State), m.Challenge, uid, Hash(token), n.Peer)
	if e != nil {
		return "", e
	}
	if x.RowsAffected() != 1 {
		return "", Denied
	}
	return n.Peer + "/sso/callback?state=" + m.State + "&code=" + code, nil
}

func (n Node) Finish(ctx context.Context, q url.Values, verifier string, uid int64, token string, profiles bool) (Profile, error) {
	var empty Profile
	state, code := q.Get("state"), q.Get("code")
	if !opaque(state) || !opaque(code) || !opaque(verifier) {
		return empty, Denied
	}
	var local any
	if uid != 0 {
		local = Hash(token)
	}
	x, e := n.DB.Exec(ctx, n.sql(`DELETE FROM @flows WHERE state=$1 AND challenge=$2 AND expires>now() AND coalesce(uid,0)=$3 AND local_token IS NOT DISTINCT FROM $4`),
		Hash(state), oauth2.S256ChallengeFromVerifier(verifier), uid, local)
	if e != nil {
		return empty, e
	}
	if x.RowsAffected() != 1 {
		return empty, Denied
	}
	answer, err := n.Call(ctx, Message{Action: "redeem", State: state, Code: code, Verifier: verifier, Profiles: profiles && uid == 0 && !n.Forum})
	if err != nil {
		return empty, err
	}
	p := answer.Profile
	if !opaque(p.Subject) || !opaque(p.Grant) || len(p.Session) != 36 {
		return empty, Denied
	}
	return p, nil
}

func (n Node) allowed() string {
	if n.Forum {
		return "NOT u.banned AND u.role<>'bot' AND (NOT c.sso_verified OR u.verified)"
	}
	// A login derived from Forum cannot become an independent credential.
	return "c.sso_reverse AND NOT u.disabled AND NOT u.admin AND NOT u.sso_managed AND u.pass<>''"
}
func (n Node) projection() string {
	if n.Forum {
		return `u.sso_sub,u.sso_grant,u.name,CASE WHEN u.verified AND c.sso_profiles AND u.sso_sync THEN coalesce(u.email,'') ELSE '' END,
 u.verified,CASE WHEN c.sso_profiles AND u.sso_sync THEN u.display ELSE '{}' END,c.sso_profiles AND u.sso_sync`
	}
	return "u.sso_sub,u.sso_grant,''::text,''::text,false,'{}'::text,false"
}
func scan(row pgx.Row, p *Profile) error {
	return row.Scan(&p.Subject, &p.Grant, &p.Name, &p.Email, &p.Verified, &p.Display, &p.Sync, &p.Session)
}
func (n Node) handle(ctx context.Context, m Message) (Message, error) {
	out := Message{Action: m.Action}
	e := n.DB.QueryRow(ctx, n.sql("SELECT sso_enabled AND sso_peer=$1,sso_profiles,sso_reverse FROM @config"), n.Peer).Scan(&out.Enabled, &out.Profiles, &out.Reverse)
	if e != nil {
		return out, e
	}
	// Only an authenticated negative check can permanently invalidate a
	// derived session. An HTTP error (including a proxy 403) is not proof.
	if m.Action == "ping" || m.Action == "check" && !out.Enabled {
		return out, nil
	}
	if !out.Enabled {
		return out, Denied
	}
	switch m.Action {
	case "linked":
		p := m.Profile
		if n.Forum || !opaque(p.Subject) || !opaque(p.Grant) {
			return out, Denied
		}
		e = n.DB.QueryRow(ctx, `SELECT EXISTS(SELECT FROM blog_people u CROSS JOIN blog_settings c WHERE
        u.sso_sub=$1 AND u.sso_grant=$2 AND u.sso_peer=$3 AND c.sso_enabled AND c.sso_peer=$3 AND `+n.allowed()+")", p.Subject, p.Grant, n.Peer).Scan(&out.Enabled)
		return out, e
	case "redeem":
		if !opaque(m.Code) || !opaque(m.State) || !opaque(m.Verifier) {
			return out, Denied
		}
		row := n.DB.QueryRow(ctx, n.sql(`WITH used AS (
    DELETE FROM @codes WHERE code=$1 AND state=$2 AND challenge=$3 AND expires>now() RETURNING sid,grant_token)
    SELECT `+n.projection()+`,s.sso_sid::text FROM used JOIN @sessions s ON s.sso_sid=used.sid
    JOIN @users u ON u.id=s.uid CROSS JOIN @config c WHERE s.sso_from IS NULL AND s.expires>now() AND u.sso_peer=$4
    AND u.sso_grant=used.grant_token AND u.sso_grant<>'' AND c.sso_enabled AND c.sso_peer=$4 AND `+n.allowed()), Hash(m.Code), Hash(m.State), oauth2.S256ChallengeFromVerifier(m.Verifier), n.Peer)
		e = scan(row, &out.Profile)
		if errors.Is(e, pgx.ErrNoRows) {
			return out, Denied
		}
		if !m.Profiles || !out.Profile.Sync {
			out.Profile.Email, out.Profile.Display, out.Profile.Verified, out.Profile.Sync = "", "", false, false
		}
		return out, e
	case "check":
		p := m.Profile
		if len(p.Session) != 36 || !opaque(p.Subject) || !opaque(p.Grant) {
			return out, Denied
		}
		e = n.DB.QueryRow(ctx, n.sql(`SELECT EXISTS(SELECT FROM @sessions s JOIN @users u ON u.id=s.uid CROSS JOIN @config c
    WHERE s.sso_sid=$1::uuid AND s.sso_from IS NULL AND s.expires>now() AND u.sso_sub=$2 AND u.sso_grant=$3 AND u.sso_peer=$4 AND c.sso_enabled AND c.sso_peer=$4 AND `+n.allowed()+")"), p.Session, p.Subject, p.Grant, n.Peer).Scan(&out.Enabled)
		return out, e
	case "profiles":
		if !n.Forum || len(m.Batch) < 1 || len(m.Batch) > 50 {
			return out, Denied
		}
		subs, grants := []string{}, []string{}
		want := make(map[string]bool, len(m.Batch))
		for _, p := range m.Batch {
			if !opaque(p.Subject) || !opaque(p.Grant) {
				return out, Denied
			}
			want[p.Subject] = p.Sync
			subs = append(subs, p.Subject)
			grants = append(grants, p.Grant)
		}
		rows, err := n.DB.Query(ctx, `SELECT `+n.projection()+`,''::text FROM users u JOIN unnest($1::text[],$2::text[]) AS b(sub,grant_token) ON u.sso_sub=b.sub AND u.sso_grant=b.grant_token CROSS JOIN config c WHERE u.sso_peer=$3 AND c.sso_enabled AND c.sso_peer=$3 AND `+n.allowed(), subs, grants, n.Peer)
		if err != nil {
			return out, err
		}
		defer rows.Close()
		for rows.Next() {
			var p Profile
			if err = scan(rows, &p); err != nil {
				return out, err
			}
			if !want[p.Subject] || !p.Sync {
				p = Profile{Grant: p.Grant, Subject: p.Subject}
			}
			out.Batch = append(out.Batch, p)
		}
		return out, rows.Err()
	case "logout":
		p := m.Profile
		if len(p.Session) != 36 || !opaque(p.Subject) || !opaque(p.Grant) {
			return out, Denied
		}
		_, e = n.DB.Exec(ctx, n.sql(`DELETE FROM @sessions s USING @users u WHERE s.uid=u.id AND u.sso_sub=$1 AND u.sso_grant=$2 AND u.sso_peer=$3 AND (s.sso_from=$4::uuid OR s.sso_sid=$4::uuid)`), p.Subject, p.Grant, n.Peer, p.Session)
		return out, e
	case "unlink":
		p := m.Profile
		if !opaque(p.Subject) || !opaque(p.Grant) {
			return out, Denied
		}
		return out, n.acceptUnlink(ctx, p)
	default:
		return out, Denied
	}
}
