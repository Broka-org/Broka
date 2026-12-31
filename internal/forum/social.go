package forum

import (
	"fmt"
	"strings"
	"time"
)

func (r *request) wall(owner int64) {
	r.data["OwnerID"] = owner
	r.data["WallPolicy"] = r.one("SELECT wall_policy FROM users WHERE id=$1", owner)["wall_policy"]
	r.data["CanPost"] = r.uid > 0 && r.mayPost(owner)
	r.socialRows(owner)
}
func (r *request) mayPost(owner int64) bool {
	return owner == r.uid || r.id(`SELECT count(*) FROM users u WHERE u.id=$1 AND NOT banned AND listed AND NOT private_profile AND NOT blocked_pair($1,$2) AND (wall_policy='everyone' OR wall_policy='followers' AND EXISTS(SELECT FROM relations WHERE uid=$2 AND other=$1 AND kind='follow'))`, owner, r.uid) > 0
}
func (r *request) socialRows(owner int64) {
	mode := r.URL.Query().Get("tab")
	id := num(r.URL.Query().Get("entry"))
	if id != 0 {
		mode = "entry"
	}
	if mode == "archive" && r.uid == 0 {
		denied()
	}
	r.data["Tab"] = mode
	r.data["Entries"] = r.rows(`SELECT s.*,u.name,u.avatar,w.name wall_name,a.filename,a.mime,
 s.story AND s.created<=now()-interval '24 hours' expired,
 (SELECT count(*) FROM social_reactions z WHERE z.entry=s.id AND NOT blocked_pair(z.uid,$1)) hearts,
 coalesce((SELECT emoji FROM social_reactions z WHERE entry=s.id AND uid=$1),'') mine
 FROM social s JOIN users u ON u.id=s.uid JOIN users w ON w.id=s.wall LEFT JOIN assets a ON a.id=s.asset AND NOT a.hidden
 WHERE NOT s.removed AND social_visible(s,$1,$2) AND ($3::bigint=0 OR s.wall=$3) AND ($4::bigint=0 OR s.id=$4)
 AND CASE $5::text
 WHEN 'archive' THEN s.uid=$1 AND s.story AND s.created<=now()-interval '24 hours'
 WHEN 'stories' THEN s.story AND s.created>now()-interval '24 hours'
 WHEN 'entry' THEN true
 WHEN 'following' THEN (s.uid=$1 OR EXISTS(SELECT FROM relations WHERE uid=$1 AND other=s.uid AND kind='follow')) AND (NOT s.story OR s.created>now()-interval '24 hours')
 ELSE NOT s.story OR s.created>now()-interval '24 hours' OR s.archive END
 ORDER BY s.id DESC LIMIT 21 OFFSET $6`, r.uid, r.scope, owner, id, mode, (page(r)-1)*20)
	entries := r.data["Entries"].([]M)
	if id > 0 && len(entries) == 0 {
		missing()
	}
	more := len(entries) > 20
	if more {
		entries = entries[:20]
		r.data["Entries"] = entries
	}
	ids := []int64{}
	by := map[int64]M{}
	for _, v := range entries {
		k := v["id"].(int64)
		ids = append(ids, k)
		by[k] = v
		v["canEdit"] = v["uid"] == r.uid
		v["canRemove"] = v["canEdit"] == true || v["wall"] == r.uid || r.admin
		a := []string{}
		if x, ok := v["except_ids"].([]any); ok {
			for _, n := range x {
				a = append(a, fmt.Sprint(n))
			}
		}
		if x, ok := v["except_ids"].([]int64); ok {
			for _, n := range x {
				a = append(a, fmt.Sprint(n))
			}
		}
		v["excluded"] = strings.Join(a, ",")
		if typ, ok := v["mime"].(string); ok {
			v["type"] = strings.Split(typ, "/")[0]
		}
	}
	if len(ids) > 0 {
		notes := r.rows(`SELECT z.*,u.name FROM unnest($1::bigint[]) k CROSS JOIN LATERAL (SELECT * FROM social_comments WHERE entry=k AND NOT blocked_pair(uid,$2) ORDER BY id DESC LIMIT 30) z JOIN users u ON u.id=z.uid ORDER BY z.id`, ids, r.uid)
		for _, n := range notes {
			v := by[n["entry"].(int64)]
			old, _ := v["notes"].([]M)
			v["notes"] = append(old, n)
		}
	}
	pagination(r, more)
}
func timeline(r *request) {
	r.data["CanPost"] = r.uid > 0
	r.data["OwnerID"] = r.uid
	r.socialRows(0)
	if mode := r.data["Tab"]; mode != "archive" && mode != "entry" {
		r.data["RecentStories"] = r.rows(`SELECT s.id,u.name,u.avatar FROM social s JOIN users u ON u.id=s.uid
 WHERE s.story AND NOT s.removed AND s.created>now()-interval '24 hours' AND social_visible(s,$1,$2)
 AND (NOT $3 OR s.uid=$1 OR EXISTS(SELECT FROM relations WHERE uid=$1 AND other=s.uid AND kind='follow'))
 ORDER BY s.created DESC,s.id DESC LIMIT 32`, r.uid, r.scope, mode == "following")
	}
	if mode := r.data["Tab"]; mode != "archive" && mode != "stories" && mode != "entry" {
		r.data["Stream"] = r.rows(`SELECT p.id,p.tid,t.title,p.body,u.name,p.created FROM posts p JOIN topics t ON t.id=p.tid JOIN users u ON u.id=p.uid
  WHERE NOT t.hidden AND NOT p.hidden AND NOT p.pending AND NOT u.banned AND t.cid=ANY($1) AND NOT blocked_pair(p.uid,$2) AND NOT blocked_pair(t.uid,$2)
  AND (NOT $3 OR p.uid=$2 OR EXISTS(SELECT FROM relations WHERE uid=$2 AND other=p.uid AND kind='follow') OR EXISTS(SELECT FROM watches WHERE uid=$2 AND tid=t.id))
  ORDER BY p.created DESC,p.id DESC LIMIT 16 OFFSET $4`, r.scope, r.uid, mode == "following", (page(r)-1)*15)
		if stream := r.data["Stream"].([]M); len(stream) > 15 {
			r.data["Stream"] = stream[:15]
			pagination(r, true)
		}
	}
	r.render("social", r.tr("فید و کاوش", "Social feed"))
}
func (r *request) audience() (string, []int64) {
	audience := allowed(r.val("audience", 1, 16), []string{"public", "private", "followers"})
	exclude := []int64{}
	for _, token := range strings.FieldsFunc(r.val("exclude", 0, 1600), func(c rune) bool { return c == ',' || c == '،' || c == ' ' }) {
		id := num(token)
		if id == 0 || id == r.uid || len(exclude) >= 100 {
			invalid()
		}
		exclude = append(exclude, id)
	}
	return audience, exclude
}
func share(r *request) {
	r.writable()
	r.limit("social", 35)
	action := r.val("action", 1, 20)
	id := num(r.PostFormValue("id"))
	dest := "/social"
	r.tx(func() {
		switch action {
		case "policy":
			r.exec("UPDATE users SET wall_policy=$2 WHERE id=$1", r.uid, allowed(r.PostFormValue("policy"), []string{"closed", "followers", "everyone"}))
			dest = fmt.Sprintf("/u/%d", r.uid)
			return
		case "create":
			wall := num(r.PostFormValue("wall"))
			if wall == 0 {
				wall = r.uid
			}
			if !r.mayPost(wall) {
				denied()
			}
			body := r.val("body", 0, 10000)
			r.filterText(body)
			tid := num(r.PostFormValue("tid"))
			pid := num(r.PostFormValue("pid"))
			shared := num(r.PostFormValue("shared"))
			if tid != 0 {
				r.id("SELECT id FROM topics WHERE id=$1 AND NOT hidden AND cid=ANY($2) AND NOT blocked_pair(uid,$3)", tid, r.scope, r.uid)
			}
			if pid != 0 {
				r.id("SELECT p.id FROM posts p JOIN topics t ON t.id=p.tid WHERE p.id=$1 AND NOT p.hidden AND NOT p.pending AND NOT t.hidden AND t.cid=ANY($2) AND NOT blocked_pair(p.uid,$3) AND NOT blocked_pair(t.uid,$3)", pid, r.scope, r.uid)
			}
			if shared != 0 {
				r.id("SELECT id FROM social s WHERE id=$1 AND shared IS NULL AND social_visible(s,$2,$3)", shared, r.uid, r.scope)
			}
			story := r.flag("story")
			audience, except := r.audience()
			if wall != r.uid && (story || audience != "public" || len(except) > 0 || tid+pid+shared != 0) {
				invalid()
			}
			asset := r.storeAsset()
			if body == "" && asset == 0 && tid == 0 && pid == 0 && shared == 0 {
				invalid()
			}
			id = r.id(`INSERT INTO social(uid,wall,body,story,audience,except_ids,archive,comments,asset,tid,pid,shared,site_type) VALUES($1,$2,$3,$4,$5,$6,$7,$8,NULLIF($9::bigint,0),NULLIF($10::bigint,0),NULLIF($11::bigint,0),NULLIF($12::bigint,0),$13) RETURNING id`, r.uid, wall, body, story, audience, except, r.flag("archive"), r.flag("comments"), asset, tid, pid, shared, r.flag("site_type"))
		default:
			s := r.one("SELECT s.* FROM social s WHERE s.id=$1 AND NOT removed AND (social_visible(s,$2,$3) OR (s.uid=$2 OR s.wall=$2 OR $4) AND $5='delete') FOR UPDATE", id, r.uid, r.scope, r.admin, action)
			owner := s["uid"] == r.uid
			manage := owner || s["wall"] == r.uid || r.admin
			switch action {
			case "delete":
				if !manage {
					denied()
				}
				r.exec("UPDATE social SET removed=true WHERE id=$1", id)
				return
			case "delete-comment":
				if r.exec("DELETE FROM social_comments WHERE entry=$1 AND id=$2 AND (uid=$3 OR $4)", id, num(r.PostFormValue("comment_id")), r.uid, manage) == 0 {
					denied()
				}
			case "comment":
				if s["comments"] != true {
					denied()
				}
				body := r.val("comment", 1, 3000)
				r.filterText(body)
				r.exec("INSERT INTO social_comments(entry,uid,body) VALUES($1,$2,$3)", id, r.uid, body)
			case "react":
				emoji := allowed(r.PostFormValue("emoji"), []string{"♥", "👏", "💡", "😂", "✨"})
				if r.exec("DELETE FROM social_reactions WHERE entry=$1 AND uid=$2 AND emoji=$3", id, r.uid, emoji) == 0 {
					r.exec("INSERT INTO social_reactions VALUES($1,$2,$3) ON CONFLICT(entry,uid) DO UPDATE SET emoji=$3", id, r.uid, emoji)
				}
			case "edit":
				if !owner {
					denied()
				}
				body := r.val("body", 0, 10000)
				r.filterText(body)
				if body == "" && s["asset"] == nil && s["tid"] == nil && s["pid"] == nil && s["shared"] == nil {
					invalid()
				}
				a, e := r.audience()
				if s["wall"] != r.uid && (a != "public" || len(e) > 0) {
					denied()
				}
				r.exec("UPDATE social SET body=$2,audience=$3,except_ids=$4,archive=$5,comments=$6,edited=now() WHERE id=$1", id, body, a, e, r.flag("archive"), r.flag("comments"))
			case "renew":
				if !owner || s["story"] != true || s["created"].(time.Time).After(time.Now().Add(-24*time.Hour)) {
					denied()
				}
				id = r.id("INSERT INTO social(uid,wall,body,story,audience,except_ids,comments,asset,tid,pid,shared,site_type) SELECT uid,wall,body,true,audience,except_ids,comments,asset,tid,pid,shared,site_type FROM social WHERE id=$1 RETURNING id", id)
			default:
				invalid()
			}
		}
		dest = fmt.Sprintf("/social?entry=%d", id)
	})
	r.redirect(dest)
}
func (r *request) topicExtras(tid int64) {
	d := r.data
	d["Attachments"] = r.rows("SELECT a.id,a.filename,a.mime,l.pid,split_part(a.mime,'/',1) AS kind FROM topic_assets l JOIN assets a ON a.id=l.asset JOIN posts p ON p.id=l.pid WHERE p.tid=$1 AND NOT p.hidden AND NOT p.pending AND NOT a.hidden AND NOT blocked_pair(p.uid,$2) ORDER BY a.id DESC LIMIT 50", tid, r.uid)
	if r.uid == 0 {
		return
	}
	d["MyPost"] = r.id("SELECT coalesce(max(id),0) FROM posts WHERE tid=$1 AND uid=$2 AND NOT hidden AND NOT pending", tid, r.uid)
	for _, x := range r.rows("SELECT * FROM topic_options WHERE tid=$1", tid) {
		d["TopicOptions"] = x
		if x["anonymous"] == true && r.feature("incognito") {
			d["Anonymous"] = true
			d["AnonNotes"] = r.rows("SELECT id,body,created,author=$1 own FROM incognito_notes WHERE tid=$2 AND NOT blocked_pair(author,$1) ORDER BY id DESC LIMIT 60", r.uid, tid)
		}
	}
}
