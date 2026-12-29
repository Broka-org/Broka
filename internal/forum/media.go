package forum

func media(r *request) {
	m := r.one(`SELECT m.picture,m.object_key FROM media m JOIN posts p ON m.pid=p.id JOIN topics t ON t.id=p.tid JOIN categories c ON c.id=t.cid WHERE ((`+visible+`AND NOT p.hidden) OR ($3 AND p.pending)) AND m.id=$2`, r.scope, r.pathID(), r.level == 2)
	if m["picture"] == nil {
		guard(r.library().CloudImage(r.w, r.Request, m))
		return
	}
	r.w.Header().Set("Content-Type", "image/jpeg")
	r.w.Write(m["picture"].([]byte))
}
