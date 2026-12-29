package forum

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

type Connector struct {
	issuer   string
	oauth    oauth2.Config
	verifier *oidc.IDTokenVerifier
}

func Discover(ctx context.Context, base, issuer, id, secret string) (*Connector, error) {
	if !strings.HasPrefix(issuer, "https://") || !strings.HasPrefix(base, "https://") || id == "" || secret == "" {
		return nil, fmt.Errorf("OIDC requires HTTPS and client credentials")
	}
	c, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	provider, err := oidc.NewProvider(c, issuer)
	if err != nil {
		return nil, err
	}
	ep := provider.Endpoint()
	if !strings.HasPrefix(ep.AuthURL, "https://") || !strings.HasPrefix(ep.TokenURL, "https://") {
		return nil, fmt.Errorf("OIDC requires HTTPS endpoints")
	}
	return &Connector{issuer, oauth2.Config{ClientID: id, ClientSecret: secret, RedirectURL: base + "/connect/callback", Endpoint: ep, Scopes: []string{oidc.ScopeOpenID}}, provider.VerifierContext(ctx, &oidc.Config{ClientID: id})}, nil
}
func connect(r *request) {
	if r.OIDC == nil {
		missing()
	}
	r.limit("connect", 10)
	if r.uid != 0 {
		r.tx(func() { r.proof() })
	}
	state, binding, nonce := random(), random(), random()
	verifier := oauth2.GenerateVerifier()
	r.exec("INSERT INTO signin_states(state,binding,verifier,nonce,uid,expires) VALUES($1,$2,$3,$4,nullif($5::bigint,0),now()+interval '5 minutes')", digest(state), digest(binding), verifier, nonce, r.uid)
	r.set("oidc", binding, 300)
	// A same-origin GET redirect permits the cross-origin OAuth navigation under form-action 'self'.
	r.set("state", state, 300)
	r.redirect("/connect/redirect")
}
func connectRedirect(r *request) {
	if r.OIDC == nil {
		missing()
	}
	state := r.cookie("state")
	x := r.one("SELECT nonce,verifier FROM signin_states WHERE state=$1 AND binding=$2 AND expires>now()", digest(state), digest(r.cookie("oidc")))
	http.Redirect(r.w, r.Request, r.OIDC.oauth.AuthCodeURL(state, oidc.Nonce(x["nonce"].(string)), oauth2.S256ChallengeOption(x["verifier"].(string))), 302)
}
func callback(r *request) {
	c := r.OIDC
	if c == nil {
		missing()
	}
	q := r.URL.Query()
	x := r.one("DELETE FROM signin_states WHERE state=$1 AND binding=$2 AND expires>now() RETURNING verifier,nonce,coalesce(uid,0) AS uid", digest(q.Get("state")), digest(r.cookie("oidc")))
	if x["uid"] != r.uid {
		denied()
	}
	r.set("oidc", "", -1)
	r.set("state", "", -1)
	token, e := c.oauth.Exchange(r.Context, q.Get("code"), oauth2.VerifierOption(x["verifier"].(string)))
	if e != nil {
		denied()
	}
	raw, _ := token.Extra("id_token").(string)
	id, e := c.verifier.Verify(r.Context, raw)
	if e != nil || id.Subject == "" || !equal(id.Nonce, x["nonce"].(string)) {
		denied()
	}
	// Only explicit account linking. Never match accounts by a third-party email claim.
	if r.uid != 0 {
		r.exec("INSERT INTO identities(issuer,subject,uid) VALUES($1,$2,$3)", c.issuer, id.Subject, r.uid)
		r.event(r.uid, "link")
		r.redirect("/security")
		return
	}
	var tok string
	r.tx(func() {
		uid := r.id("SELECT u.id FROM users u JOIN identities i ON i.uid=u.id WHERE i.issuer=$1 AND i.subject=$2 AND NOT u.banned FOR UPDATE OF u", c.issuer, id.Subject)
		tok = r.beginLogin(uid)
	})
	r.welcome(tok)
}
