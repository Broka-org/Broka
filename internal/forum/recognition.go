package forum

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"broka/internal/brokaai"
)

func (r *request) number(key string, min, max int) int {
	v, e := strconv.Atoi(r.val(key, 1, 10))
	if e != nil || v < min || v > max {
		invalid()
	}
	return v
}
func (r *request) cohort() any {
	if r.PostFormValue("cohort") == "" {
		return nil
	}
	return r.number("cohort", 1000, 2999)
}
func serviceAdmin(r *request) {
	if !r.primary() {
		denied()
	}
	r.w.Header().Set("Cache-Control", "private, no-store")
	if r.Method == "POST" {
		op := r.val("op", 1, 20)
		if op == "check" {
			r.limit("ai-probe", 3)
			d := r.one("SELECT endpoint FROM ai_service WHERE enabled")
			_, e := brokaai.Infer(r.Context, r.DB, r.uid, d["endpoint"].(string), brokaai.Request{Feature: "check", Instruction: "Reply only OK.", Text: "Connection check"})
			if e != nil {
				r.redirect("/admin/ai?status=failed")
				return
			}
			r.redirect("/admin/ai?status=ok")
			return
		}
		r.tx(func() {
			switch op {
			case "save":
				settings := brokaai.Settings{Endpoint: r.val("endpoint", 1, 500), Model: r.val("model", 1, 140), Vision: r.val("vision", 0, 140), Audio: r.val("audio", 0, 140), Key: r.val("token", 0, 4096), Daily: r.number("daily", 1, 100000), Personal: r.number("personal", 1, 10000)}
				for _, k := range brokaai.Features {
					if !r.flag(k) {
						settings.Disabled = append(settings.Disabled, k)
					}
				}
				if brokaai.Save(r.Context, r.db, settings) != nil {
					fail(422, "نشانی، مدل، کلید جدید و کلید رمزگذاری سرور را بررسی کنید.", "Check the URL, model, new API key and server encryption key.")
				}
			case "pause":
				r.exec("UPDATE ai_service SET enabled=false,revision=revision+1,changed=now()")
			case "delete":
				if !r.flag("confirm") {
					invalid()
				}
				r.exec("LOCK TABLE ai_service IN EXCLUSIVE MODE")
				r.exec("DELETE FROM ai_service")
				r.exec("UPDATE ai_person SET consent='{}',accepted='' WHERE accepted<>''")
			default:
				invalid()
			}
			r.audit("ai-"+op, 0)
		})
		r.redirect("/admin/ai?status=saved")
		return
	}
	d := r.data
	d["SecureView"] = true
	d["Unlocked"] = brokaai.Unlocked()
	d["Result"] = r.URL.Query().Get("status")
	d["Service"] = M{"daily": 500, "personal": 20}
	off := map[string]bool{}
	if rows := r.rows("SELECT endpoint, model, vision, audio, enabled, daily, personal, array_to_string(disabled,',') disabled FROM ai_service"); len(rows) > 0 {
		d["Service"] = rows[0]
		for _, v := range strings.Split(rows[0]["disabled"].(string), ",") {
			off[v] = true
		}
	}
	labels := []string{"دست‌خط", "آواتار", "ایموجی", "برند", "نگارش", "نشان", "گفتار", "خلاصه", "پروفایل"}
	features := []M{}
	for i, k := range brokaai.Features {
		features = append(features, M{"id": k, "label": r.tr(labels[i], k), "allowed": !off[k], "installed": r.feature("ai-" + k)})
	}
	d["Services"] = features
	d["Meter"] = r.rows("SELECT feature,calls,successes FROM ai_meter WHERE day=current_date AND actor=0 AND feature<>'*' ORDER BY feature")
	r.render("ai-admin", r.tr("مدیریت بروکا AI", "Broka AI settings"))
}

var socialIcons = []string{"♥", "👏", "💡", "😂", "✨"}

func recognition(r *request) {
	r.adminOnly()
	if r.Method == "POST" {
		action := r.val("op", 1, 20)
		r.tx(func() {
			id := num(r.PostFormValue("id"))
			switch action {
			case "points":
				kind := allowed(r.val("kind", 1, 12), []string{"topic", "social"})
				code := r.val("code", 1, 30)
				if kind == "social" && !slices.Contains(socialIcons, code) {
					invalid()
				}
				if kind == "topic" && code != "like" && len(r.rows("SELECT code FROM reactions WHERE code=$1", code)) == 0 {
					invalid()
				}
				r.exec("INSERT INTO reaction_values VALUES($1,$2,$3) ON CONFLICT(kind,code) DO UPDATE SET points=$3", kind, code, r.number("points", -1000, 1000))
			case "badge":
				color := allowed(r.val("color", 2, 12), []string{"jade", "amber", "indigo", "rose", "sky"})
				team := num(r.PostFormValue("team"))
				year := r.cohort()
				if team == 0 && year != nil {
					invalid()
				}
				if team > 0 {
					r.id("SELECT id FROM teams WHERE id=$1", team)
				}
				vals := []any{team, year, r.val("label", 1, 80), r.val("symbol", 1, 8), color, r.val("detail", 0, 280)}
				if id == 0 {
					id = r.id("INSERT INTO distinctions(team,cohort,label,symbol,color,detail) VALUES(nullif($1::bigint,0),$2,$3,$4,$5,$6) RETURNING id", vals...)
				} else {
					r.id("UPDATE distinctions SET team=nullif($1::bigint,0),cohort=$2,label=$3,symbol=$4,color=$5,detail=$6 WHERE id=$7 RETURNING id", append(vals, id)...)
				}
				if team != 0 && r.id("SELECT count(*) FROM distinctions_grants WHERE badge=$1", id) > 0 {
					fail(422, "ابتدا نشان‌های دستی را لغو کنید.", "Revoke manual grants before assigning a group.")
				}
			case "toggle":
				r.id("UPDATE distinctions SET enabled=NOT enabled WHERE id=$1 RETURNING id", id)
			case "remove":
				if !r.flag("confirm") {
					invalid()
				}
				r.id("DELETE FROM distinctions WHERE id=$1 RETURNING id", id)
			case "grant":
				member := r.id("SELECT id FROM users WHERE lower(name)=lower($1) AND NOT banned", r.val("member", 1, 40))
				r.id("SELECT id FROM distinctions WHERE id=$1 AND team IS NULL FOR SHARE", id)
				r.exec("INSERT INTO distinctions_grants VALUES($1,$2,now()+nullif($3::int,0)*interval '1 day') ON CONFLICT(badge,uid) DO UPDATE SET expires=excluded.expires", id, member, r.number("days", 0, 36500))
			case "revoke":
				r.exec("DELETE FROM distinctions_grants WHERE badge=$1 AND uid=$2", id, num(r.PostFormValue("uid")))
			case "cohort":
				r.id("UPDATE memberships SET cohort=$3 WHERE team=$1 AND uid=$2 RETURNING uid", num(r.PostFormValue("team")), id, r.cohort())
			default:
				invalid()
			}
			r.audit("recognition-"+action, id)
		})
		r.redirect("/admin/recognition")
		return
	}
	d := r.data
	d["Rewards"] = r.rows(`SELECT a.*,coalesce(v.points,1) points FROM (SELECT 'topic' kind,code,symbol,fa,en FROM reactions UNION ALL SELECT 'topic','like','♥','پسند','Like' UNION ALL SELECT 'social',s,s,'پروفایل','Social' FROM unnest($1::text[]) s) a LEFT JOIN reaction_values v USING(kind,code) ORDER BY a.kind,a.code`, socialIcons)
	d["Teams"] = r.rows("SELECT id,name FROM teams ORDER BY name")
	d["Badges"] = r.rows("SELECT d.*,t.name FROM distinctions d LEFT JOIN teams t ON t.id=d.team ORDER BY d.id DESC")
	d["Grants"] = r.rows("SELECT g.*,u.name,d.label FROM distinctions_grants g JOIN users u ON g.uid=u.id JOIN distinctions d ON d.id=g.badge ORDER BY g.badge DESC,g.uid LIMIT 51 OFFSET $1", (page(r)-1)*50)
	grants := d["Grants"].([]M)
	pagination(r, len(grants) > 50)
	d["Grants"] = grants[:min(50, len(grants))]
	if id := num(r.URL.Query().Get("edit")); id != 0 {
		d["EditBadge"] = r.one("SELECT * FROM distinctions WHERE id=$1", id)
	}
	r.render("recognition", r.tr("نشان‌ها و امتیازها", "Badges and points"))
}
func (r *request) honours(owner int64) {
	r.data["Earned"] = r.rows(`SELECT DISTINCT d.id,d.symbol,d.color,d.detail,d.label,m.cohort FROM distinctions d
 LEFT JOIN memberships m ON m.team=d.team AND m.uid=$1 AND (m.expires IS NULL OR m.expires>now())
 LEFT JOIN distinctions_grants g ON g.badge=d.id AND g.uid=$1 AND (g.expires IS NULL OR g.expires>now())
 WHERE d.enabled AND ((d.team IS NULL AND g.uid IS NOT NULL) OR (m.team IS NOT NULL AND (d.cohort IS NULL OR d.cohort=m.cohort))) ORDER BY d.id`, owner)
	for _, x := range r.data["Earned"].([]M) {
		year := ""
		if x["cohort"] != nil {
			year = fmt.Sprint(x["cohort"])
		}
		x["label"] = strings.ReplaceAll(x["label"].(string), "{year}", year)
	}
	r.data["Reputation"] = r.id(`SELECT coalesce(sum(points),0)::bigint FROM (
 SELECT coalesce(v.points,1) points FROM posts p JOIN topics t ON t.id=p.tid JOIN likes l ON l.pid=p.id JOIN users u ON u.id=l.uid LEFT JOIN reaction_values v ON v.kind='topic' AND v.code=l.reaction
 WHERE p.uid=$1 AND l.uid<>$1 AND NOT p.hidden AND NOT p.pending AND NOT t.hidden AND t.cid=ANY($3) AND NOT u.banned AND NOT blocked_pair(l.uid,$2) AND NOT blocked_pair(t.uid,$2)
 UNION ALL SELECT coalesce(v.points,1) FROM social s JOIN social_reactions z ON z.entry=s.id JOIN users u ON u.id=z.uid LEFT JOIN reaction_values v ON v.kind='social' AND v.code=z.emoji
 WHERE s.uid=$1 AND z.uid<>$1 AND NOT u.banned AND NOT blocked_pair(z.uid,$2) AND social_visible(s,$2,$3)) scores`, owner, r.uid, r.scope)
}
