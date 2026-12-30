package forum

import (
	"encoding/json"
	"fmt"
	"net/mail"
	"strconv"
	"strings"
	"time"
)

type stylePack struct {
	Version int    `json:"version"`
	Accent  string `json:"accent"`
	Density string `json:"density"`
	Corners string `json:"corners"`
}

func exportStyle(r *request) {
	r.adminOnly()
	c := r.data["Config"].(M)
	r.w.Header().Set("Content-Disposition", `attachment; filename="broka-style.json"`)
	r.w.Header().Set("Content-Type", "application/json")
	check(json.NewEncoder(r.w).Encode(stylePack{1, c["accent"].(string), c["density"].(string), c["corners"].(string)}))
}
func (r *request) style() {
	p := stylePack{1, r.val("accent", 0, 16), r.val("density", 0, 16), r.val("corners", 0, 16)}
	if f := r.val("style", 0, 2048); f != "" {
		p = stylePack{}
		decoder := json.NewDecoder(strings.NewReader(f))
		decoder.DisallowUnknownFields()
		if !json.Valid([]byte(f)) || decoder.Decode(&p) != nil || p.Version != 1 {
			invalid()
		}
	}
	r.exec("UPDATE config SET accent=$1,density=$2,corners=$3", allowed(p.Accent, []string{"purple", "blue", "teal", "rose"}), allowed(p.Density, []string{"normal", "compact"}), allowed(p.Corners, []string{"round", "square"}))
}
func (r *request) fields(id int64, editing bool) {
	r.data["Fields"] = r.rows(`SELECT f.id,f.fa,f.en,f.format,f.required,f.public,coalesce(v.value,'') AS value FROM attributes f LEFT JOIN attributes_public v ON v.field=f.id AND v.uid=$1 WHERE f.enabled AND ($2 OR f.public AND v.value IS NOT NULL) ORDER BY f.id`, id, editing)
}
func (r *request) saveFields() {
	for _, f := range r.rows("SELECT id,required,format,revision FROM attributes WHERE enabled") {
		key := fmt.Sprintf("field%d", f["id"])
		if !r.PostForm.Has(key) && f["required"] != true {
			continue
		}
		val := r.val(key, 0, 160)
		if f["required"] == true && val == "" {
			invalid()
		}
		if val != "" {
			switch f["format"] {
			case "email":
				a, e := mail.ParseAddress(val)
				if e != nil || a.Address != val {
					invalid()
				}
			case "date":
				if _, e := time.Parse("2006-01-02", val); e != nil {
					invalid()
				}
			case "url":
				httpsLink(val)
			case "number":
				if _, e := strconv.ParseInt(val, 10, 64); e != nil {
					invalid()
				}
			}
		}
		r.filterText(val)
		if val == "" {
			r.exec("DELETE FROM attributes_public WHERE uid=$1 AND field=$2", r.uid, f["id"])
			continue
		}
		r.exec("INSERT INTO attributes_public(uid,field,value,revision) VALUES($1,$2,$3,$4) ON CONFLICT(uid,field) DO UPDATE SET value=excluded.value,revision=excluded.revision", r.uid, f["id"], val, f["revision"])
	}
}
func (r *request) customize(action string, id int64) {
	r.exec("SELECT pg_advisory_xact_lock(4732012)")
	switch action {
	case "attribute":
		if r.id("SELECT count(*) FROM attributes") >= 30 {
			invalid()
		}
		r.exec("INSERT INTO attributes(fa,en) VALUES($1,$2)", r.val("fa", 1, 50), r.val("en", 1, 50))
	case "toggle-field":
		r.exec("UPDATE attributes SET enabled=NOT enabled WHERE id=$1", id)
	case "emoji":
		if r.id("SELECT count(*) FROM reactions") >= 32 {
			invalid()
		}
		r.exec("INSERT INTO reactions(symbol,fa,en) VALUES($1,$2,$3)", r.val("symbol", 1, 10), r.val("fa", 1, 32), r.val("en", 1, 32))
	case "toggle-emoji":
		r.exec("UPDATE reactions SET enabled=NOT enabled WHERE code=$1", r.val("code", 1, 30))
	case "challenge":
		fa, en, answer := r.val("fa", 0, 180), r.val("en", 0, 180), r.val("answer", 0, 80)
		if (fa != "" || en != "" || answer != "") && (fa == "" || en == "" || answer == "") {
			invalid()
		}
		r.exec("UPDATE config SET challenge_fa=$1,challenge_en=$2,answer=$3", fa, en, answer)
	case "style":
		r.style()
	}
}
