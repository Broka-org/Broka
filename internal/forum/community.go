package forum

import (
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

var mentionRE = regexp.MustCompile(`@\[([^\]\n]{2,40})\]|@([\pL\pN_]{2,40})`)

func (r *request) filterText(body string) {
	if r.level == 2 {
		return
	}
	s := strings.ToLower(body)
	for _, term := range strings.Split(r.data["Config"].(M)["blocked_words"].(string), "\n") {
		if word := strings.TrimSpace(term); word != "" && strings.Contains(s, strings.ToLower(word)) {
			fail(422, "این نوشته شامل عبارت غیرمجاز است.", "This message contains a blocked phrase.")
		}
	}
}
func (r *request) pending() bool {
	if r.level == 2 {
		return false
	}
	switch r.data["Config"].(M)["review_mode"] {
	case "all":
		return true
	case "first":
		return !r.one("SELECT EXISTS(SELECT FROM posts p JOIN topics t ON t.id=p.tid WHERE p.uid=$1 AND NOT p.hidden AND NOT t.hidden) AS trusted", r.uid)["trusted"].(bool)
	}
	return false
}
func (r *request) publishNotice(tid, pid, cid, author int64, body string, root, public, bot bool) {
	names := []string{}
	for _, m := range mentionRE.FindAllStringSubmatch(body, 12) {
		names = append(names, strings.ToLower(m[1]+m[2]))
	}
	// A watcher mentioned in the same post receives a single, higher-priority alert.
	r.exec(`WITH mentioned AS (
 INSERT INTO notices(uid,actor,tid,kind)
 SELECT id,$2,$1,'mention' FROM users u WHERE lower(name)=ANY($3) AND mention_alerts AND NOT banned AND id<>$2
 AND NOT EXISTS(SELECT FROM relations WHERE uid=u.id AND other=$2 AND kind='ignore') RETURNING uid)
 SELECT notify_page($4,0,statement_timestamp(),ARRAY(SELECT uid FROM mentioned))`, tid, author, names, pid)
	if public && !bot {
		event := "reply.created"
		if root {
			event = "topic.created"
		}
		r.exec("INSERT INTO deliveries(plugin,pid,event) SELECT name,$1,$2 FROM integrations WHERE enabled", pid, event)
	}
}

func (r *request) review(pid int64, accept bool) {
	r.staff()
	p := r.one(`SELECT p.uid,p.tid,p.root,p.body,t.cid,u.role,t.hidden AS topic_hidden FROM posts p JOIN topics t ON t.id=p.tid JOIN users u ON u.id=p.uid WHERE p.id=$1 AND p.pending FOR UPDATE OF t,p`, pid)
	tid, cid, uid := p["tid"].(int64), p["cid"].(int64), p["uid"].(int64)
	root := p["root"].(bool)
	r.exec("UPDATE posts SET pending=false,hidden=$2 WHERE id=$1", pid, !accept)
	if !accept {
		if root {
			r.exec("UPDATE posts SET hidden=false WHERE id=$1", pid)
		}
		return
	}
	if root {
		r.exec("UPDATE topics SET hidden=false,active=now() WHERE id=$1", tid)
	} else {
		if p["topic_hidden"] == true {
			denied()
		}
		r.exec("UPDATE topics SET replies=replies+1,active=now() WHERE id=$1", tid)
	}
	r.publishNotice(tid, pid, cid, uid, p["body"].(string), root, r.public[cid], p["role"] == "bot")
}
func (r *request) rate(t, p M) {
	r.open(t)
	if p["uid"] == r.uid || !((t["kind"] == "suggestion" && p["root"] == true) || (t["kind"] == "question" && p["root"] == false)) {
		denied()
	}
	w, err := strconv.Atoi(r.PostFormValue("weight"))
	if err != nil || (w != -1 && w != 1) {
		invalid()
	}
	r.exec("INSERT INTO ratings(pid,uid,weight) VALUES($1,$2,$3) ON CONFLICT(pid,uid) DO UPDATE SET weight=excluded.weight", p["id"], r.uid, w)
	score := r.id("SELECT coalesce(sum(weight),0) FROM ratings WHERE pid=$1", p["id"])
	r.exec("UPDATE posts SET score=$2 WHERE id=$1", p["id"], score)
	if p["root"] == true {
		r.exec("UPDATE topics SET score=$2 WHERE id=$1", t["id"], score)
	}
}
func preferences(r *request) {
	r.require()
	site := r.val("website", 0, 250)
	if site != "" {
		httpsLink(site)
	}
	r.filterText(r.val("signature", 0, 240))
	r.tx(func() {
		r.saveFields()
		if r.flag("weekly-form") {
			if r.flag("weekly") {
				if r.Mailer == nil {
					denied()
				}
				if r.exec("INSERT INTO digest_preferences(uid,english) SELECT id,$2 FROM users WHERE id=$1 AND verified AND NOT banned ON CONFLICT(uid) DO UPDATE SET english=excluded.english", r.uid, r.en) == 0 {
					denied()
				}
			} else {
				r.exec("DELETE FROM digest_preferences WHERE uid=$1", r.uid)
			}
		}
		if r.flag("privacy-form") {
			r.exec("UPDATE users SET private_profile=$1 WHERE id=$2", r.flag("private"), r.uid)
		}
		r.exec("UPDATE users SET signature=$2,website=$3,allow_dm=$4,auto_watch=$5,mention_alerts=$6 WHERE id=$1", r.uid, r.val("signature", 0, 240), site, r.flag("dm"), r.flag("auto"), r.flag("mentions"))
	})
	r.redirect("/account")
}
func httpsLink(s string) {
	u, e := url.Parse(s)
	if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		invalid()
	}
}
func (r *request) flag(k string) bool { return r.PostFormValue(k) == "on" }
func relation(r *request) {
	r.require()
	id := r.pathID()
	if id == r.uid {
		invalid()
	}
	r.id("SELECT id FROM users WHERE id=$1 AND listed AND NOT banned", id)
	kind := allowed(r.PostFormValue("kind"), []string{"follow", "ignore"})
	r.tx(func() {
		if r.exec("DELETE FROM relations WHERE uid=$1 AND other=$2 AND kind=$3", r.uid, id, kind) == 0 {
			r.exec("INSERT INTO relations VALUES($1,$2,$3) ON CONFLICT(uid,other) DO UPDATE SET kind=excluded.kind", r.uid, id, kind)
		}
	})
	r.back()
}
func watchCategory(r *request) {
	r.require()
	id := r.pathID()
	if _, ok := r.openIDs[id]; !ok {
		missing()
	}
	if r.exec("DELETE FROM category_watches WHERE uid=$1 AND cid=$2", r.uid, id) == 0 {
		r.exec("INSERT INTO category_watches VALUES($1,$2) ON CONFLICT DO NOTHING", r.uid, id)
	}
	r.back()
}
func discover(r *request) {
	r.data["Searches"] = r.rows(r.library().Query("activity", "collections"), r.uid)
	mode := r.URL.Query().Get("mode")
	sql := r.library().Query("activity", "events")
	if mode == "following" {
		r.require()
		sql += " AND EXISTS(SELECT FROM relations WHERE uid=$2 AND other=p.uid AND kind='follow')"
	}
	if before := num(r.URL.Query().Get("before")); before > 0 {
		sql += fmt.Sprintf(" AND p.id<%d", before)
	}
	size := r.library().Rule("activity", "pageSize", 30)
	items := r.rows(sql+fmt.Sprintf(" ORDER BY p.id DESC LIMIT %d", size+1), r.scope, r.uid)
	if len(items) > size {
		r.data["Older"] = queryURL(r.URL.RequestURI(), "before", fmt.Sprint(items[size-1]["id"]))
		items = items[:size]
	}
	r.data["Activity"] = items
	r.data["Following"] = mode == "following"
	r.render("activity", r.tr("تازه‌های انجمن", "Latest activity"))
}

func roomList(r *request) {
	r.require()
	r.data["Rooms"] = r.rows("SELECT r.*,p.starred FROM rooms r JOIN participants p ON p.room=r.id WHERE p.uid=$1 ORDER BY p.starred DESC,r.updated DESC LIMIT 100", r.uid)
	if id := num(r.URL.Query().Get("id")); id > 0 {
		r.data["Room"] = r.one("SELECT r.*,r.seal_id::text AS seal,p.starred FROM rooms r JOIN participants p ON p.room=r.id WHERE p.uid=$1 AND r.id=$2", r.uid, id)
		r.data["People"] = r.rows("SELECT u.name,u.id FROM participants p JOIN users u ON u.id=p.uid WHERE room=$1 ORDER BY p.joined", id)
		r.data["Chat"] = r.messagePage(r.rows("SELECT rp.id,rp.uid,rp.sealed,rp.body,rp.at,u.name,u.avatar,'group:'||rm.seal_id::text AS scope FROM room_posts rp JOIN users u ON u.id=rp.uid JOIN rooms rm ON rm.id=rp.room JOIN participants p ON p.room=rp.room AND p.uid=$2 WHERE rp.room=$1 AND rp.id>p.first_sealed AND rp.id<$3 ORDER BY rp.id DESC LIMIT 51", id, r.uid, r.messageCursor()))
	}
	r.render("rooms", r.tr("مکالمه‌های گروهی", "Group conversations"))
}
func rooms(r *request) {
	r.writable()
	r.limit("rooms", 20)
	id := num(r.PostFormValue("room"))
	act := r.val("action", 1, 20)
	r.tx(func() {
		if act == "create" {
			if !roomToken.MatchString(r.PostFormValue("seal")) {
				invalid()
			}
			id = r.id("INSERT INTO rooms(subject,owner,seal_id) VALUES($1,$2,$3::uuid) RETURNING id", r.val("subject", 2, 120), r.uid, r.PostFormValue("seal"))
			r.exec("INSERT INTO participants(room,uid) VALUES($1,$2)", id, r.uid)
		}
		room := r.one("SELECT r.owner FROM rooms r JOIN participants p ON p.room=r.id WHERE p.uid=$1 AND r.id=$2 FOR UPDATE OF r", r.uid, id)
		switch act {
		case "create", "invite":
			if room["owner"] != r.uid {
				denied()
			}
			if r.id("SELECT count(*) FROM participants WHERE room=$1", id) >= 30 {
				invalid()
			}
			if r.exec(`INSERT INTO participants(room,uid,first_sealed) SELECT $1,u.id,(SELECT coalesce(max(id),0) FROM room_posts WHERE room=$1) FROM users u JOIN messenger_keys k ON k.uid=u.id WHERE lower(name)=lower($2) AND NOT banned AND listed AND allow_dm AND allow_invite AND pass IS NOT NULL AND (NOT contacts_only OR EXISTS(SELECT FROM relations WHERE uid=u.id AND other=$3 AND kind='follow')) AND NOT EXISTS(SELECT FROM relations WHERE ((uid=u.id AND other=$3) OR (uid=$3 AND other=u.id)) AND kind='ignore')`, id, r.val("name", 2, 40), r.uid) != 1 {
				invalid()
			}
			if act == "invite" {
				return
			}
			fallthrough
		case "send":
			body := r.sealed("group", id, 5000)
			r.exec("INSERT INTO room_posts(room,uid,body,sealed) VALUES($1,$2,$3,true)", id, r.uid, body)
			r.exec("UPDATE rooms SET updated=now() WHERE id=$1", id)
		case "star":
			r.exec("UPDATE participants SET starred=NOT starred WHERE uid=$1 AND room=$2", r.uid, id)
		case "leave":
			r.exec("DELETE FROM participants WHERE uid=$1 AND room=$2", r.uid, id)
			if room["owner"] == r.uid {
				r.exec("UPDATE rooms SET owner=coalesce((SELECT uid FROM participants WHERE room=$1 ORDER BY joined LIMIT 1),owner) WHERE id=$1", id)
			}
			id = 0
		default:
			invalid()
		}
	})
	r.redirect(fmt.Sprintf("/rooms?id=%d", id))
}
