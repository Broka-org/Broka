package forum

import "strings"

// Both the topic and the post must still match the revisions the editor saw.
func (r *request) editorial() {
	id := num(r.URL.Query().Get("post"))
	if id != 0 {
		r.data["Edit"] = r.one(`SELECT p.id,p.tid,p.root,p.body,(p.picture IS NOT NULL OR p.object_key IS NOT NULL) AS picture,p.xmin::text AS pv,t.xmin::text AS tv,t.title,t.prefix,t.cid,array_to_string(t.tags,', ') AS tags,u.name,ARRAY(SELECT id FROM media WHERE pid=p.id ORDER BY id) AS attachments FROM posts p JOIN topics t ON t.id=p.tid JOIN users u ON u.id=p.uid WHERE p.id=$1 AND t.cid=ANY($2::bigint[]) AND NOT p.hidden AND NOT t.hidden`, id, r.scope)
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if len(q) > 300 {
		invalid()
	}
	items := r.rows(`SELECT p.id,p.root,p.tid,p.created,left(p.body,125) AS excerpt,u.name,t.title FROM posts p JOIN topics t ON t.id=p.tid JOIN users u ON u.id=p.uid WHERE t.cid=ANY($1::bigint[]) AND NOT t.hidden AND NOT p.hidden AND ($2='' OR norm(t.title) LIKE '%'||norm($2)||'%' OR p.search @@ plainto_tsquery('simple',norm($2)) OR norm(u.name)=norm($2)) ORDER BY p.id DESC LIMIT 21 OFFSET $3`, r.scope, q, (page(r)-1)*20)
	r.data["Content"] = items[:min(len(items), 20)]
	pagination(r, len(items) > 20)
}
func (r *request) editContent(id int64) {
	tid := r.id("SELECT tid FROM posts WHERE id=$1", id)
	t := r.one("SELECT xmin::text AS stamp FROM topics WHERE id=$1 AND cid=ANY($2::bigint[]) AND NOT hidden FOR UPDATE", tid, r.scope)
	p := r.one("SELECT xmin::text AS stamp,root,body FROM posts WHERE id=$1 AND tid=$2 AND NOT hidden FOR UPDATE", id, tid)
	if t["stamp"] != r.PostFormValue("tv") || p["stamp"] != r.PostFormValue("pv") {
		fail(409, "گفتگو تغییر کرده است. نسخهٔ تازه را باز کنید.", "The discussion changed. Reopen the latest version.")
	}
	if p["root"] == true {
		cid := num(r.PostFormValue("category"))
		if _, ok := r.openIDs[cid]; !ok {
			denied()
		}
		tags := clean(strings.Split(strings.ReplaceAll(r.val("tags", 0, 250), "،", ","), ","), 6, 36)
		r.exec("UPDATE topics SET title=$2,cid=$3,prefix=$4,tags=$5 WHERE id=$1", tid, r.val("title", 4, 180), cid, r.val("prefix", 0, 24), tags)
	}
	body := r.val("body", 1, 50000)
	if body != p["body"] {
		r.exec("INSERT INTO revisions(uid,pid,body) VALUES($1,$2,$3)", r.uid, id, p["body"])
	}
	r.exec("UPDATE posts SET body=$1,edited=now() WHERE id=$2", body, id)
	pics := upload(r)
	if len(pics) > 0 && r.flag("remove") {
		invalid()
	}
	if len(pics) > 0 || r.flag("remove") {
		var first []byte
		if len(pics) > 0 {
			first = pics[0]
		}
		r.exec("UPDATE posts SET picture=$1,object_key=NULL WHERE id=$2", first, id)
		r.exec("DELETE FROM media WHERE pid=$1", id)
		for i := 1; i < len(pics); i++ {
			r.exec("INSERT INTO media(pid,picture) VALUES($1,$2)", id, pics[i])
		}
	}
}
