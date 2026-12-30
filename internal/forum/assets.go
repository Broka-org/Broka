package forum

import (
	"broka/internal/library"
	"bytes"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func (r *request) assetDesk() {
	r.data["Rules"] = r.rows("SELECT * FROM asset_rules ORDER BY kind,subject")
	r.data["Assets"] = r.rows("SELECT a.id,a.uid,u.name,a.filename,a.bytes,a.hidden,a.created FROM assets a JOIN users u ON u.id=a.uid WHERE $1::bigint=0 OR a.uid=$1 ORDER BY id DESC LIMIT 100 OFFSET $2", num(r.URL.Query().Get("uid")), (page(r)-1)*100)
}
func (r *request) assetAdmin(k string, id int64) {
	r.mustRight("files")
	if k == "rule" || k == "delete-rule" {
		r.adminOnly()
		kind := allowed(r.val("kind", 1, 12), []string{"all", "user", "role", "team"})
		sub := r.val("subject", 0, 24)
		switch kind {
		case "all":
			sub = "*"
		case "role":
			allowed(sub, []string{"member", "mod", "admin", "bot"})
		case "team":
			r.id("SELECT id FROM teams WHERE id=$1", num(sub))
		case "user":
			r.id("SELECT id FROM users WHERE id=$1", num(sub))
		}
		if k == "delete-rule" {
			r.exec("DELETE FROM asset_rules WHERE kind=$1 AND subject=$2", kind, sub)
			return
		}
		mb, e := strconv.Atoi(r.val("mb", 1, 3))
		if e != nil || mb < 0 || mb > 128 {
			invalid()
		}
		quota, e := strconv.Atoi(r.val("quota", 1, 7))
		if e != nil || quota < 0 || quota > 1048576 {
			invalid()
		}
		r.exec("INSERT INTO asset_rules VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(kind,subject) DO UPDATE SET mb=$3,quota=$4,allowlist=$5,denylist=$6", kind, sub, mb, quota, r.val("allow", 0, 1600), r.val("deny", 0, 1600))
		return
	}
	if k == "erase" {
		r.erase(id)
		return
	}
	r.exec("UPDATE assets SET hidden=$2 WHERE id=$1", id, k == "hide")
}
func (r *request) erase(id int64) {
	r.exec(`WITH gone AS (DELETE FROM assets WHERE id=$1 RETURNING object_key) INSERT INTO retired_objects SELECT object_key FROM gone WHERE object_key IS NOT NULL ON CONFLICT DO NOTHING`, id)
}
func (r *request) rules() []M {
	return r.rows(`SELECT * FROM asset_rules a WHERE kind='all' OR kind='user' AND subject=$1::bigint::text OR kind='role' AND subject=(SELECT role FROM users WHERE id=$1) OR kind='team' AND EXISTS(SELECT FROM memberships WHERE uid=$1 AND team::text=a.subject AND (expires IS NULL OR expires>now()))`, r.uid)
}
func (r *request) checkUpload(name string, n int64, used int64, rules []M) {
	if len(rules) == 0 {
		if n > int64(r.data["Config"].(M)["media_mb"].(int32))<<20 {
			invalid()
		}
		return
	}
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(name)), ".")
	for _, a := range rules {
		match := func(key string) bool {
			for _, v := range strings.FieldsFunc(strings.ToLower(a[key].(string)), func(c rune) bool { return c == ',' || c == ' ' || c == '،' }) {
				if v == "*" || strings.TrimPrefix(v, ".") == ext {
					return true
				}
			}
			return false
		}
		if n > int64(a["mb"].(int32))<<20 || used+n > int64(a["quota"].(int32))<<20 || match("denylist") || a["allowlist"] != "" && !match("allowlist") {
			fail(413, "نوع یا حجم فایل خارج از محدودهٔ مجاز است.", "File type, size or account quota exceeded.")
		}
	}
}
func (r *request) storeAsset() int64 {
	if r.MultipartForm == nil || len(r.MultipartForm.File["asset"]) == 0 {
		return 0
	}
	h := r.MultipartForm.File["asset"][0]
	name := filepath.Base(h.Filename)
	if h.Size <= 0 || h.Size > 128<<20 || len(name) > 220 || strings.ContainsAny(name, "\r\n\x00/\\") {
		invalid()
	}
	r.id("SELECT id FROM users WHERE id=$1 FOR UPDATE", r.uid)
	r.checkUpload(name, h.Size, r.id("SELECT upload_used($1)", r.uid), r.rules())
	f, e := h.Open()
	check(e)
	defer f.Close()
	body, e := io.ReadAll(io.LimitReader(f, h.Size+1))
	check(e)
	if int64(len(body)) != h.Size {
		invalid()
	}
	typ := http.DetectContentType(body)
	switch typ {
	case "image/jpeg", "image/png", "image/webp", "image/gif", "audio/mpeg", "audio/wave", "audio/ogg", "video/mp4", "video/webm", "application/ogg":
	default:
		typ = "application/octet-stream"
	}
	if r.URL.Path == "/files" && num(r.PostFormValue("pid")) > 0 && (r.flag("capture") || strings.HasPrefix(typ, "video/") || strings.HasPrefix(typ, "audio/") || typ == "application/ogg") {
		sample := body[:min(len(body), 65536)]
		voice := strings.HasPrefix(typ, "audio/") || typ == "application/ogg" || typ == "video/webm" && bytes.Contains(sample, []byte("A_OPUS")) && !bytes.Contains(sample, []byte("V_")) || typ == "video/mp4" && bytes.Contains(sample, []byte("soun")) && !bytes.Contains(sample, []byte("vide"))
		k := "video"
		if voice {
			k = "voice"
		}
		if r.flag("capture") && (typ == "application/octet-stream" || strings.HasPrefix(typ, "image/") || k != r.PostFormValue("captureKind") || !r.feature("recorder")) {
			denied()
		}
		x := r.one("SELECT coalesce(o.voice,false) voice,coalesce(o.video,false) video FROM posts p LEFT JOIN topic_options o ON o.tid=p.tid WHERE p.id=$1", num(r.PostFormValue("pid")))
		if x[k] != true {
			denied()
		}
		if voice && typ == "video/webm" {
			typ = "audio/webm"
		}
		if voice && typ == "video/mp4" {
			typ = "audio/mp4"
		}
	}
	var key any
	if r.data["Config"].(M)["storage"] == "s3" {
		k := "file-" + random()
		if library.Storage().PutAsset(r.Context, k, typ, body) != nil {
			fail(503, "ذخیره‌ساز پاسخ نداد.", "Storage unavailable.")
		}
		key = k
		body = nil
	}
	return r.id("INSERT INTO assets(uid,filename,mime,bytes,content,object_key) VALUES($1,$2,$3,$4,$5,$6) RETURNING id", r.uid, name, typ, h.Size, body, key)
}
func files(r *request) {
	r.require()
	if r.Method == "POST" {
		r.writable()
		r.tx(func() {
			if r.flag("delete") {
				id := r.id("SELECT id FROM assets WHERE uid=$1 AND id=$2 FOR UPDATE", r.uid, num(r.PostFormValue("id")))
				r.erase(id)
				return
			}
			pid := num(r.PostFormValue("pid"))
			var t M
			if pid != 0 {
				t = r.getTopic(r.id("SELECT tid FROM posts WHERE uid=$1 AND id=$2 AND NOT hidden", r.uid, pid))
				r.open(t)
			}
			id := r.storeAsset()
			if id == 0 {
				invalid()
			}
			if pid != 0 {
				r.exec("INSERT INTO topic_assets VALUES($1,$2)", pid, id)
			}
		})
		r.redirect("/files")
		return
	}
	r.data["Assets"] = r.rows("SELECT id,filename,bytes,hidden FROM assets WHERE uid=$1 ORDER BY id DESC LIMIT 100", r.uid)
	r.data["Rules"] = r.rules()
	r.render("files", r.tr("فایل‌های من", "My files"))
}
func asset(r *request) {
	id := r.pathID()
	rec := r.one("SELECT uid,filename,mime,object_key,hidden FROM assets WHERE id=$1", id)
	if !r.can("files", 0) {
		if rec["hidden"] == true {
			missing()
		}
		if rec["uid"] != r.uid && r.id(`SELECT count(*) FROM (SELECT FROM social s WHERE asset=$1 AND social_visible(s,$2,$3) UNION ALL SELECT FROM topic_assets a JOIN posts p ON p.id=a.pid JOIN topics t ON t.id=p.tid WHERE a.asset=$1 AND t.cid=ANY($3) AND NOT t.hidden AND NOT p.hidden AND NOT p.pending AND NOT blocked_pair(p.uid,$2) AND NOT blocked_pair(t.uid,$2)) v`, id, r.uid, r.scope) == 0 {
			missing()
		}
	}
	typ := rec["mime"].(string)
	disp := "inline"
	if typ == "application/octet-stream" {
		disp = "attachment"
	}
	w := r.w
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Content-Disposition", mime.FormatMediaType(disp, map[string]string{"filename": rec["filename"].(string)}))
	w.Header().Set("Content-Type", typ)
	if key, ok := rec["object_key"].(string); ok {
		res, err := library.Storage().GetAsset(r.Context, key, r.Header.Get("Range"))
		if err != nil {
			fail(503, "دریافت ناموفق بود.", "File unavailable.")
		}
		defer res.Body.Close()
		if res.StatusCode != 200 && res.StatusCode != 206 {
			missing()
		}
		for _, h := range []string{"Content-Range", "Content-Length", "Accept-Ranges"} {
			if x := res.Header.Get(h); x != "" {
				w.Header().Set(h, x)
			}
		}
		w.WriteHeader(res.StatusCode)
		io.Copy(w, res.Body)
		return
	}
	b := r.one("SELECT content FROM assets WHERE id=$1", id)["content"].([]byte)
	http.ServeContent(w, r.Request, fmt.Sprint(id), time.Time{}, bytes.NewReader(b))
}
