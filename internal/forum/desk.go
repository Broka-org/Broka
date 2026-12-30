package forum

import (
	"broka/internal/library"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"
)

func (r *request) feature(k string) bool { return library.Enabled(r.data["Config"].(M), k) }
func (r *request) primary() bool         { return r.admin && r.data["Config"].(M)["primary_admin"] == r.uid }
func (r *request) ip() string {
	h, _, e := net.SplitHostPort(r.RemoteAddr)
	if e != nil {
		h = r.RemoteAddr
	}
	a, e := netip.ParseAddr(h)
	if e != nil {
		return ""
	}
	return a.Unmap().String()
}
func (r *request) accessGate() bool {
	ip := r.ip()
	if !r.admin && ip != "" && r.id("SELECT count(*) FROM sanctions WHERE network >>= $1::inet AND revoked IS NULL AND (expires IS NULL OR expires>now())", ip) > 0 {
		denied()
	}
	if r.uid == 0 || r.bot {
		return false
	}
	a := r.one(`SELECT EXISTS(SELECT FROM staff_rights WHERE uid=$1) delegated, EXISTS(SELECT FROM attributes f WHERE f.enabled AND f.required AND NOT EXISTS(SELECT FROM attributes_public a WHERE a.uid=$1 AND a.field=f.id AND a.revision=f.revision AND a.value<>'')) incomplete,
 EXISTS(SELECT FROM sanctions WHERE target=$1 AND kind='suspend' AND revoked IS NULL AND (expires IS NULL OR expires>now())) suspended,
 EXISTS(SELECT FROM sanctions WHERE target=$1 AND kind='mute' AND revoked IS NULL AND (expires IS NULL OR expires>now())) quiet,
 EXISTS(SELECT FROM sanctions WHERE target=$1 AND kind='review' AND revoked IS NULL AND (expires IS NULL OR expires>now())) review`, r.uid)
	if a["suspended"] == true && !r.admin {
		denied()
	}
	r.data["Review"] = a["review"]
	r.data["Desk"] = r.level == 2 || a["delegated"] == true
	r.data["Primary"] = r.primary()
	if ip != "" {
		r.exec("UPDATE sessions SET seen=now(),ip=$2::inet WHERE token=$1 AND (seen<now()-interval '3 minutes' OR ip IS DISTINCT FROM $2::inet)", digest(r.cookie("session")), ip)
	}
	switch r.URL.Path {
	case "/logout", "/security", "/complete", "/language", "/verify", "/password", "/account":
		return false
	}
	if a["incomplete"] == true && !r.admin {
		if r.Method == "POST" {
			fail(403, "ابتدا اطلاعات حساب را کامل کنید.", "Complete your profile first.")
		}
		if strings.HasPrefix(r.URL.Path, "/extension/") || r.URL.Path == "/brand.png" || r.URL.Path == "/favicon.png" {
			return false
		}
		r.redirect("/complete")
		return true
	}
	if r.Method == "POST" && !r.admin && (a["quiet"] == true || r.data["Me"].(M)["muted"] == true) {
		switch r.URL.Path {
		case "/support", "/display", "/privacy", "/read":
		default:
			denied()
		}
	}
	return false
}
func complete(r *request) {
	r.require()
	if r.Method == "POST" {
		r.tx(func() { r.saveFields() })
		r.redirect("/")
		return
	}
	r.fields(r.uid, true)
	r.render("complete", r.tr("تکمیل حساب", "Complete profile"))
}
func (r *request) can(permission string, scope int64) bool {
	if r.admin || (permission == "reports" && r.level == 2) {
		return true
	}
	return r.id("SELECT count(*) FROM staff_rights WHERE uid=$1 AND permission=$2 AND (scope=0 OR scope=$3)", r.uid, permission, scope) > 0
}
func (r *request) mustRight(k string) {
	if !r.can(k, 0) {
		denied()
	}
}
func (r *request) target(id int64) {
	u := r.one("SELECT role,EXISTS(SELECT FROM staff_rights WHERE uid=$1) delegated FROM users WHERE id=$1 FOR UPDATE", id)
	if id == r.uid || u["role"] == "admin" || (!r.admin && (u["role"] != "member" || u["delegated"] == true)) {
		denied()
	}
}
func (r *request) reportAction(id int64) {
	x := r.one(`SELECT s.*,t.cid FROM reports s JOIN posts p ON p.id=s.pid JOIN topics t ON t.id=p.tid WHERE s.id=$1 FOR UPDATE OF s`, id)
	cid := x["cid"].(int64)
	if !r.can("reports", cid) {
		denied()
	}
	who := num(r.PostFormValue("assignee"))
	st := r.val("state", 1, 16)
	priority := num(r.PostFormValue("priority"))
	if priority < 1 || priority > 3 || (st != "open" && st != "closed") {
		invalid()
	}
	if who != 0 && r.id(`SELECT count(*) FROM users u WHERE NOT banned AND id=$1 AND (role IN ('admin','mod') OR EXISTS(SELECT FROM staff_rights WHERE uid=$1 AND permission='reports' AND scope IN (0,$2)))`, who, cid) == 0 {
		denied()
	}
	if r.exec("UPDATE reports SET closed=$2,assignee=nullif($3::bigint,0),priority=$4,revision=revision+1 WHERE id=$1 AND revision=$5", id, st == "closed", who, priority, num(r.PostFormValue("revision"))) != 1 {
		fail(409, "گزارش تغییر کرده است.", "Report changed. Reload first.")
	}
	r.exec("INSERT INTO case_notes(report,uid,body) VALUES($1,$2,$3)", id, r.uid, r.val("note", 1, 1600))
}
func (r *request) sanction() {
	r.mustRight("sanctions")
	kind := allowed(r.val("kind", 1, 14), []string{"suspend", "mute", "review", "kick", "network"})
	var target, tid, network, until any
	if kind == "network" {
		r.adminOnly()
		value := r.val("cidr", 2, 54)
		if ip, e := netip.ParseAddr(value); e == nil {
			value = ip.Unmap().String() + "/" + strconv.Itoa(ip.Unmap().BitLen())
		}
		prefix, e := netip.ParsePrefix(value)
		if e != nil || prefix.Bits() < 16 || prefix.Addr().Is4In6() || prefix.Addr().Is6() && prefix.Bits() < 48 {
			invalid()
		}
		network = prefix.Masked().String()
	} else {
		id := num(r.PostFormValue("uid"))
		r.target(id)
		target = id
		if kind == "kick" {
			tid = r.id("SELECT id FROM topics WHERE id=$1", num(r.PostFormValue("tid")))
		}
		if kind == "suspend" {
			r.exec("DELETE FROM sessions WHERE uid=$1", id)
			r.exec("DELETE FROM challenges WHERE uid=$1", id)
		}
	}
	hours, err := strconv.Atoi(r.PostFormValue("hours"))
	if err != nil || hours < 0 || hours > 87600 || hours == 0 && !r.admin {
		invalid()
	}
	if hours > 0 {
		until = time.Now().Add(time.Duration(hours) * time.Hour)
	}
	r.exec("INSERT INTO sanctions(actor,kind,target,tid,network,reason,expires) VALUES($1,$2,$3,$4,$5,$6,$7)", r.uid, kind, target, tid, network, r.val("reason", 3, 800), until)
}
func (r *request) deskAction() {
	action := r.val("action", 1, 24)
	id := num(r.PostFormValue("id"))
	switch action {
	case "right":
		r.adminOnly()
		r.target(id)
		k := allowed(r.val("permission", 2, 15), []string{"reports", "support", "files", "sanctions", "sessions", "games"})
		scope := num(r.PostFormValue("scope"))
		if scope != 0 {
			if k != "reports" {
				invalid()
			}
			r.id("SELECT id FROM categories WHERE id=$1", scope)
		}
		if r.flag("remove") {
			r.exec("DELETE FROM staff_rights WHERE uid=$1 AND permission=$2 AND scope=$3", id, k, scope)
		} else {
			r.exec("INSERT INTO staff_rights VALUES($1,$2,$3) ON CONFLICT DO NOTHING", id, k, scope)
		}
	case "report":
		r.reportAction(id)
	case "sanction":
		r.sanction()
	case "revoke":
		r.mustRight("sanctions")
		if r.exec("UPDATE sanctions SET revoked=now(),revoker=$2 WHERE id=$1 AND revoked IS NULL AND (actor=$2 OR $3)", id, r.uid, r.admin) != 1 {
			denied()
		}
	case "end-session":
		r.mustRight("sessions")
		owner := r.id("SELECT uid FROM sessions WHERE id=$1", id)
		r.target(owner)
		r.exec("DELETE FROM sessions WHERE id=$1", id)
	case "field":
		r.adminOnly()
		r.exec(`UPDATE attributes SET required=$2,public=$3,format=$4,revision=revision+CASE WHEN $5 OR format<>$4 THEN 1 ELSE 0 END WHERE id=$1`, id, r.flag("required"), r.flag("public"), allowed(r.PostFormValue("format"), []string{"text", "email", "url", "number", "date"}), r.flag("confirm"))
	case "options":
		r.adminOnly()
		r.id("SELECT id FROM topics WHERE id=$1", id)
		r.exec("INSERT INTO topic_options VALUES($1,$2,$3,$4) ON CONFLICT(tid) DO UPDATE SET anonymous=$2,voice=$3,video=$4", id, r.flag("anonymous"), r.flag("voice"), r.flag("video"))
	case "rule", "delete-rule", "hide", "unhide", "erase":
		r.assetAdmin(action, id)
	default:
		invalid()
	}
	r.audit("desk."+action, id)
}
func desk(r *request) {
	r.require()
	if r.data["Desk"] != true {
		denied()
	}
	if r.Method == "POST" {
		r.tx(r.deskAction)
		r.redirect("/desk")
		return
	}
	d := r.data
	d["Cases"] = r.rows(`SELECT s.*,p.body,t.cid,t.title,t.id tid,coalesce(a.name,'—') agent, ARRAY(SELECT u.name||' · '||n.body FROM case_notes n JOIN users u ON u.id=n.uid WHERE report=s.id ORDER BY n.id DESC LIMIT 10) notes FROM reports s JOIN posts p ON p.id=s.pid JOIN topics t ON t.id=p.tid LEFT JOIN users a ON a.id=s.assignee WHERE ($1 OR EXISTS(SELECT FROM staff_rights WHERE uid=$2 AND permission='reports' AND scope IN (0,t.cid))) AND s.closed=$3 AND (NOT $4 OR assignee=$2) ORDER BY s.priority DESC,s.id DESC LIMIT 100 OFFSET $5`, r.level == 2, r.uid, r.URL.Query().Has("closed"), r.URL.Query().Has("mine"), (page(r)-1)*100)
	// The picker and the transactional check use the same category scope.
	reports := d["Cases"].([]M)
	if len(reports) > 0 {
		ids := make([]int64, 0, len(reports))
		for _, report := range reports {
			ids = append(ids, report["cid"].(int64))
		}
		eligible := map[int64][]M{}
		for _, staff := range r.rows(`SELECT c.cid,u.id,u.name FROM (SELECT DISTINCT unnest($1::bigint[]) AS cid)c
   CROSS JOIN LATERAL (SELECT id,name FROM users u WHERE NOT banned AND (role IN ('admin','mod')
   OR EXISTS(SELECT FROM staff_rights WHERE uid=u.id AND permission='reports' AND scope IN (0,c.cid))) ORDER BY u.id LIMIT 400) u`, ids) {
			cid := staff["cid"].(int64)
			eligible[cid] = append(eligible[cid], staff)
		}
		for _, report := range reports {
			report["staff"] = eligible[report["cid"].(int64)]
		}
	}
	if r.admin {
		d["Rights"] = r.rows("SELECT s.*,u.name FROM staff_rights s JOIN users u ON u.id=s.uid ORDER BY u.id LIMIT 500")
		d["Fields"] = r.rows("SELECT * FROM attributes ORDER BY id")
		d["TopicsOpt"] = r.rows("SELECT o.*,t.title FROM topic_options o JOIN topics t ON t.id=o.tid ORDER BY o.tid DESC LIMIT 60")
	}
	if r.can("sanctions", 0) {
		d["ManageSanctions"] = true
		d["Sanctions"] = r.rows("SELECT *,coalesce(network::text,target::text) subject FROM sanctions WHERE revoked IS NULL AND (expires IS NULL OR expires>now()) AND ($1 OR network IS NULL) ORDER BY id DESC LIMIT 100", r.admin)
	}
	if r.can("sessions", 0) {
		d["ManageSessions"] = true
		d["Devices"] = r.rows(`SELECT s.id,s.uid,u.name,s.agent,s.seen,host(ip) ip,coalesce((SELECT count(DISTINCT v.uid) FROM sessions v WHERE v.ip=s.ip AND v.expires>now()),0) shared FROM sessions s JOIN users u ON u.id=s.uid WHERE s.expires>now() AND ($1 OR u.role='member') AND ($2::bigint=0 OR s.uid=$2) ORDER BY seen DESC LIMIT 100`, r.admin, num(r.URL.Query().Get("uid")))
	}
	if r.can("files", 0) {
		d["ManageFiles"] = true
		r.assetDesk()
	}
	r.render("desk", r.tr("مرکز مدیریت", "Management center"))
}
func support(r *request) {
	r.require()
	d := r.data
	staff := r.can("support", 0)
	d["SupportStaff"] = staff
	id := num(r.URL.Query().Get("id"))
	if r.Method == http.MethodPost {
		r.limit("help", 15)
		r.tx(func() {
			if id == 0 {
				id = r.id("INSERT INTO cases(uid,title) VALUES($1,$2) RETURNING id", r.uid, r.val("title", 3, 160))
			} else {
				c := r.one("SELECT uid,closed FROM cases WHERE id=$1 AND (uid=$2 OR $3) FOR UPDATE", id, r.uid, staff)
				if c["closed"] == true && !staff {
					denied()
				}
				if staff {
					who := num(r.PostFormValue("assignee"))
					if who != 0 && r.id("SELECT count(*) FROM users WHERE id=$1 AND NOT banned AND (role='admin' OR EXISTS(SELECT FROM staff_rights WHERE uid=$1 AND permission='support'))", who) == 0 {
						denied()
					}
					r.exec("UPDATE cases SET closed=$2,assignee=NULLIF($3::bigint,0) WHERE id=$1", id, r.flag("closed"), who)
				}
			}
			r.exec("INSERT INTO case_notes(ticket,uid,body) VALUES($1,$2,$3)", id, r.uid, r.val("body", 1, 6000))
			r.exec("UPDATE cases SET updated=now() WHERE id=$1", id)
		})
		r.redirect("/support?id=" + strconv.FormatInt(id, 10))
		return
	}
	d["Tickets"] = r.rows("SELECT * FROM cases WHERE uid=$1 OR $2 ORDER BY closed,updated DESC LIMIT 100 OFFSET $3", r.uid, staff, (page(r)-1)*100)
	if id > 0 {
		d["Ticket"] = r.one("SELECT * FROM cases WHERE id=$1 AND (uid=$2 OR $3)", id, r.uid, staff)
		d["Notes"] = r.rows("SELECT n.*,u.name FROM case_notes n JOIN users u ON u.id=n.uid WHERE ticket=$1 ORDER BY n.id", id)
	}
	r.render("support", r.tr("پشتیبانی", "Support"))
}
func (r *request) kicked(tid int64) bool {
	return r.uid != 0 && r.id("SELECT count(*) FROM sanctions WHERE kind='kick' AND target=$1 AND tid=$2 AND revoked IS NULL AND (expires IS NULL OR expires>now())", r.uid, tid) > 0
}

func resolveRef(r *request) {
	kind := r.PathValue("kind")
	id := r.id("SELECT new_id FROM legacy WHERE source=$1 AND kind=$2 AND old_id=$3", r.PathValue("source"), kind, r.pathID())
	var path string
	switch kind {
	case "user":
		r.id("SELECT id FROM users WHERE id=$1 AND NOT banned AND (id=$2 OR $3 OR (listed AND NOT private_profile AND (NOT profile_members OR $2<>0) AND NOT blocked_pair(id,$2)))", id, r.uid, r.level == 2)
		path = "/u/"
	case "topic":
		r.id("SELECT id FROM topics WHERE id=$1 AND cid=ANY($2) AND NOT hidden", id, r.scope)
		path = "/t/"
	case "post":
		r.id("SELECT p.id FROM posts p JOIN topics t ON t.id=p.tid WHERE p.id=$1 AND t.cid=ANY($2) AND NOT p.hidden AND NOT t.hidden AND NOT p.pending", id, r.scope)
		path = "/p/"
	default:
		missing()
	}
	r.redirect(path + strconv.FormatInt(id, 10))
}
