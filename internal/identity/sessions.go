package identity

import (
	"context"
	"crypto/sha256"
	"sync"
	"time"
)

// Validate only derived sessions. Local sessions never depend on this network.
// The source can revoke a specific session without invalidating another device.
func (n Node) Validate(ctx context.Context, c, user map[string]any, token string) bool {
	source, _ := user["sso_from"].(string)
	if source == "" {
		return true
	}
	if !n.Enabled(c) || user["sso_peer"] != n.Peer || user["sso_grant"] == "" {
		return false
	}
	if n.Forum && (c["sso_reverse"] != true || user["sso_reverse"] != true || user["role"] != "member" || c["sso_verified"] == true && user["verified"] != true) {
		return false
	}
	if !n.Forum && user["admin"] == true {
		return false
	}
	if user["fresh"] == true {
		return true
	}
	p := Profile{Session: source, Subject: user["sso_sub"].(string), Grant: user["sso_grant"].(string)}
	return n.revalidate(ctx, p, token)
}

type checkKey struct {
	node                    Node
	session, subject, grant string
	token                   [32]byte
}
type flight struct {
	done    chan struct{}
	allowed bool
}

var checking = struct {
	sync.Mutex
	pending map[checkKey]*flight
}{pending: make(map[checkKey]*flight)}

// Coalesce only currently running requests for one exact local session.
// An outage must not consume the whole site's request budget. Never cache
// failures or grant access after the freshness window without a signed reply.
func (n Node) revalidate(ctx context.Context, p Profile, token string) bool {
	key := checkKey{n, p.Session, p.Subject, p.Grant, sha256.Sum256([]byte(token))}
	checking.Lock()
	task := checking.pending[key]
	if task == nil {
		if len(checking.pending) >= 32 {
			checking.Unlock()
			return false
		}
		task = &flight{done: make(chan struct{})}
		checking.pending[key] = task
		go func() {
			c, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
			defer cancel()
			ok := n.checkRemote(c, p, token)
			checking.Lock()
			task.allowed = ok
			delete(checking.pending, key)
			close(task.done)
			checking.Unlock()
		}()
	}
	checking.Unlock()
	select {
	case <-task.done:
		return task.allowed
	case <-ctx.Done():
		return false
	}
}
func (n Node) checkRemote(ctx context.Context, p Profile, token string) bool {
	source := p.Session
	out, err := n.Call(ctx, Message{Action: "check", Profile: p})
	if err != nil || !out.Enabled {
		if token != "" && err == nil {
			n.DB.Exec(ctx, n.sql("DELETE FROM @sessions WHERE token=$1 AND sso_from IS NOT NULL"), Hash(token))
		}
		return false
	}
	// Pre-session MFA challenge.
	if token == "" {
		return true
	}
	x, e := n.DB.Exec(ctx, n.sql("UPDATE @sessions SET sso_checked=now() WHERE token=$1 AND sso_from=$2::uuid AND expires>now()"), Hash(token), source)
	return e == nil && x.RowsAffected() == 1
}

func (n Node) EndBoth(ctx context.Context, token string) bool {
	var p Profile
	if !n.Ready() {
		return false
	}
	err := n.DB.QueryRow(ctx, n.sql(`SELECT u.sso_sub,u.sso_grant,coalesce(s.sso_from,s.sso_sid)::text FROM @sessions s JOIN @users u ON s.uid=u.id WHERE s.token=$1 AND u.sso_peer=$2 AND u.sso_grant<>''`), Hash(token), n.Peer).Scan(&p.Subject, &p.Grant, &p.Session)
	if err != nil {
		return false
	}
	c, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	_, err = n.Call(c, Message{Action: "logout", Profile: p})
	return err == nil
}

func Probe(ctx context.Context, n Node) (string, Message) {
	response, err := n.Call(ctx, Message{Action: "ping"})
	if err != nil {
		return "error", Message{}
	}
	if !response.Enabled {
		return "off", response
	}
	return "on", response
}
