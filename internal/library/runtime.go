package library

import (
	"broka/internal/catalog"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/arnodel/golua/code"
	rt "github.com/arnodel/golua/runtime"
	"github.com/jackc/pgx/v5"
)

// A program is compiled once per catalog snapshot. Calls get fresh globals.
// No loader, package library, network, debug, standard library or Go callbacks.
type program struct {
	unit   *code.Unit
	page   *template.Template
	access string
	hooks  map[string]string
}

var running = make(chan struct{}, 32)
var keyPattern = regexp.MustCompile("^[A-Za-z0-9._-]{1,48}$")
var badCode = errors.New("invalid or over-budget package program")

func values(m map[string]string) rt.Value {
	t := rt.NewTable()
	for k, v := range m {
		t.Set(rt.StringValue(k), rt.StringValue(v))
	}
	return rt.TableValue(t)
}
func stringsFrom(v rt.Value) (map[string]string, error) {
	m := map[string]string{}
	if v.IsNil() {
		return m, nil
	}
	t, ok := v.TryTable()
	if !ok {
		return nil, badCode
	}
	k := rt.NilValue
	size := 0
	for {
		next, val, ok := t.Next(k)
		if !ok {
			return nil, badCode
		}
		if next.IsNil() {
			return m, nil
		}
		key, ok := next.TryString()
		if !ok || !keyPattern.MatchString(key) {
			return nil, badCode
		}
		value, ok := val.TryString()
		size += len(key) + len(value)
		if !ok || size > 65536 || len(m) >= 256 || !utf8.ValidString(value) || strings.ContainsRune(value, 0) {
			return nil, badCode
		}
		m[key] = value
		k = next
	}
}

type response struct {
	view, state, meta map[string]string
	save              bool
}

func (p *program) run(in, form, state map[string]string) (out response, err error) {
	select {
	case running <- struct{}{}:
		defer func() { <-running }()
	default:
		return out, badCode
	}
	defer func() {
		if recover() != nil {
			err = badCode
		}
	}()
	r := rt.New(io.Discard)
	defer r.Close(&err)
	thread := r.MainThread()
	_, err = thread.CallContext(rt.RuntimeContextDef{HardLimits: rt.RuntimeResources{Cpu: 200000, Memory: 2 << 20, Millis: 100}}, func() error {
		env := rt.NewTable()
		env.Set(rt.StringValue("request"), values(in))
		env.Set(rt.StringValue("form"), values(form))
		env.Set(rt.StringValue("state"), values(state))
		v, e := rt.Call1(thread, rt.FunctionValue(r.LoadLuaUnit(p.unit, rt.TableValue(env))))
		if e != nil {
			return badCode
		}
		t, ok := v.TryTable()
		if !ok {
			return badCode
		}
		if out.view, e = stringsFrom(t.Get(rt.StringValue("view"))); e != nil {
			return e
		}
		if out.meta, e = stringsFrom(t.Get(rt.StringValue("meta"))); e != nil {
			return e
		}
		saved := t.Get(rt.StringValue("save"))
		if !saved.IsNil() {
			out.save = true
			out.state, e = stringsFrom(saved)
		}
		return e
	})
	return
}
func compileProgram(b catalog.Bundle) (p *program, err error) {
	raw := b.Files["server.lua"]
	if len(raw) == 0 {
		if b.Files["page.html"] != nil {
			return nil, badCode
		}
		return nil, nil
	}
	if len(raw) > 48<<10 || !utf8.Valid(raw) {
		return nil, badCode
	}
	defer func() {
		if recover() != nil {
			p = nil
			err = badCode
		}
	}()
	r := rt.New(io.Discard)
	defer r.Close(&err)
	var unit *code.Unit
	_, err = r.MainThread().CallContext(rt.RuntimeContextDef{HardLimits: rt.RuntimeResources{Cpu: 4000000, Memory: 16 << 20, Millis: 500}}, func() error {
		u, _, e := r.CompileLuaChunk(b.ID, raw)
		unit = u
		return e
	})
	if err != nil {
		return nil, err
	}
	p = &program{unit: unit}
	spec, e := p.run(map[string]string{"event": "describe"}, nil, nil)
	if e != nil || spec.meta["api"] != "1" || spec.save {
		return nil, badCode
	}
	p.access = spec.meta["access"]
	p.hooks = spec.meta
	if p.hooks["widget"] != "" && (p.hooks["widget"] != "on" || p.hooks["storage"] != "site" || b.Files["page.html"] == nil) {
		return nil, badCode
	}
	switch spec.meta["storage"] {
	case "", "user", "site":
	default:
		return nil, badCode
	}
	if body, ok := b.Files["page.html"]; ok {
		if len(body) > 128<<10 {
			return nil, badCode
		}
		switch p.access {
		case "member", "admin", "public":
		default:
			return nil, badCode
		}
		p.page, err = template.New("page").Parse(string(body))
		if err != nil {
			return nil, err
		}
	} else if p.access != "" {
		return nil, badCode
	}
	return p, nil
}
func (p Panel) programs() map[string]entry {
	packs, _ := p.Config["_packs"].(map[string]entry)
	return packs
}
func (p Panel) input(event, lang string) map[string]string {
	role := "guest"
	if p.UID > 0 {
		role = "member"
	}
	if p.Admin {
		role = "admin"
	}
	return map[string]string{"event": event, "product": p.product(), "role": role, "lang": lang, "uid": fmt.Sprint(p.UID)}
}
func (p Panel) Menu() []catalog.Item {
	var items []catalog.Item
	for _, v := range p.programs() {
		if v.program == nil || v.program.page == nil || !p.canOpen(v.program) {
			continue
		}
		items = append(items, v.Item)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ID < items[j].ID })
	return items
}
func (p Panel) canOpen(s *program) bool {
	return s.access == "public" || s.access == "member" && p.UID > 0 || s.access == "admin" && p.Admin
}

// Gate supplies only the operation and explicit, bounded arguments to a
// capability. A guest cannot perform an action that the host forbids.
func (p Panel) Gate(id, op string, fields map[string]string) int {
	if !Enabled(p.Config, id) {
		return 404
	}
	v := p.programs()[id]
	if v.program == nil {
		return 0
	} // v12 legacy bundles and native Messenger.
	return call(v.program, p.input(op, ""), fields)
}
func call(prog *program, in, fields map[string]string) int {
	out, err := prog.run(in, fields, nil)
	if err != nil || out.save {
		return 503
	}
	return decision(out.meta["decision"])
}
func decision(d string) int {
	switch d {
	case "allow":
		return 0
	case "forbid":
		return 403
	case "reject":
		return 422
	case "missing":
		return 404
	}
	return 503
}

// Policy returns only a decision. A legacy bundle uses the old default.
// Any failure inside an active program denies the operation.
func (p Panel) Policy(id, event string, fields map[string]string, fallback bool) bool {
	if !Enabled(p.Config, id) {
		return false
	}
	v := p.programs()[id]
	if v.program == nil || v.program.hooks[event] != "on" {
		return fallback
	}
	return p.Gate(id, event, fields) == 0
}
func (p Panel) Before(event string, fields map[string]string) int {
	for _, v := range p.programs() {
		if v.program == nil || v.program.hooks[event] != "on" {
			continue
		}
		if n := p.Gate(v.ID, event, fields); n != 0 {
			return n
		}
	}
	return 0
}

func fields(v url.Values) (map[string]string, error) {
	m := map[string]string{}
	size := 0
	for k, a := range v {
		if k == "csrf" || k == "back" {
			continue
		}
		if len(a) != 1 || !keyPattern.MatchString(k) || !utf8.ValidString(a[0]) || strings.ContainsRune(a[0], 0) {
			return nil, badCode
		}
		size += len(k) + len(a[0])
		if size > 16384 || len(m) >= 48 {
			return nil, badCode
		}
		m[k] = a[0]
	}
	return m, nil
}

// Page uses a per-product, per-package, per-account row. A transaction
// serializes writes and checks the package epoch to reject stale forms.
func (p Panel) Page(ctx context.Context, r *http.Request, d M, lang, csrf string) int {
	id := r.PathValue("addon")
	v, ok := p.programs()[id]
	if !ok || v.program == nil || v.program.page == nil {
		return 404
	}
	if !p.canOpen(v.program) {
		return 403
	}
	post := r.Method == "POST"
	site := v.program.hooks["storage"] == "site"
	if post && (p.UID == 0 || site && !p.Admin) {
		return 403
	}
	if post && r.PostForm.Get("revision") != v.SHA256 {
		return 409
	}
	params := r.URL.Query()
	if post {
		params = r.PostForm
	}
	form, err := fields(params)
	if err != nil {
		return 422
	}
	input := p.input("page", lang)
	input["method"] = r.Method
	input["path"] = r.PathValue("path")
	if len(input["path"]) > 256 {
		return 422
	}
	table := "package_state"
	if p.Blog {
		table = "blog_package_state"
	}
	predicate := "package=$1 AND uid=$2"
	keys := []any{id, p.UID}
	insert := "INSERT INTO " + table + "(package,uid) VALUES($1,$2) ON CONFLICT DO NOTHING"
	if site {
		table = strings.TrimSuffix(table, "state") + "site"
		predicate = "package=$1"
		keys = []any{id}
		insert = "INSERT INTO " + table + "(package) VALUES($1) ON CONFLICT DO NOTHING"
	}
	cfg, _, _, _ := p.names()
	var result response
	status := 0
	err = pgx.BeginFunc(ctx, p.DB, func(tx pgx.Tx) error {
		state := map[string]string{}
		if post {
			var epoch int64
			if err := tx.QueryRow(ctx, "SELECT bundle_epoch FROM "+cfg+" FOR SHARE").Scan(&epoch); err != nil {
				return err
			}
			if epoch != p.Config["bundle_epoch"] {
				status = 409
				return badCode
			}
			if _, err := tx.Exec(ctx, insert, keys...); err != nil {
				return err
			}
		}
		if site || p.UID > 0 {
			q := "SELECT data FROM " + table + " WHERE " + predicate
			if post {
				q += " FOR UPDATE"
			}
			if e := tx.QueryRow(ctx, q, keys...).Scan(&state); e != nil && !errors.Is(e, pgx.ErrNoRows) {
				return e
			}
		}
		res, e := v.program.run(input, form, state)
		if e != nil {
			return e
		}
		if status = decision(res.meta["decision"]); status != 0 {
			return badCode
		}
		if res.save {
			if !post {
				return badCode
			}
			raw, e := json.Marshal(res.state)
			if e != nil || len(raw) > 65536 {
				status = 422
				return badCode
			}
			_, e = tx.Exec(ctx, fmt.Sprintf("UPDATE %s SET data=$%d,updated=now() WHERE %s", table, len(keys)+1, predicate), append(keys, raw)...)
			if e != nil {
				return e
			}
		}
		result = res
		return nil
	})
	if status != 0 {
		return status
	}
	if err != nil {
		return 503
	}
	if result.meta["format"] == "json" {
		d["ExtensionJSON"] = result.view
		return 0
	}
	if post {
		return 0
	}
	var html boundedHTML
	model := M{"Widget": false, "View": result.view, "CSRF": csrf, "Language": lang, "Revision": v.SHA256, "Base": p.Prefix + "/x/" + id}
	if v.program.page.Execute(&html, model) != nil {
		return 503
	}
	d["ExtensionPage"] = template.HTML(html.String())
	d["ExtensionTitle"] = v.English
	if lang == "fa" {
		d["ExtensionTitle"] = v.Name
	}
	d["Index"] = false
	return 0
}

type boundedHTML struct{ strings.Builder }

func (h *boundedHTML) Write(b []byte) (int, error) {
	if h.Len()+len(b) > 256<<10 {
		return 0, badCode
	}
	return h.Builder.Write(b)
}

// JSONResult serves only the view explicitly returned by the extension.
// Credentials, state and the host page model are never serialized here.
func JSONResult(w http.ResponseWriter, d M) bool {
	w.Header().Set("Cache-Control", "private, no-store")
	if view, ok := d["ExtensionJSON"].(map[string]string); ok {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_ = json.NewEncoder(w).Encode(view)
		return true
	}
	return false
}

// Widgets are opt-in, read-only views. The program sees its own site state,
// never a staff page, private conversation or another package's view model.
func (p Panel) Widgets(ctx context.Context, view, lang string) []template.HTML {
	if p.Standalone {
		return nil
	}
	switch view {
	case "home", "feed", "article", "thread":
	default:
		return nil
	}
	packs := p.programs()
	var ids []string
	for id, v := range packs {
		prog := v.program
		if prog != nil && prog.page != nil && prog.hooks["widget"] == "on" && p.canOpen(prog) {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	sort.Strings(ids)
	table := "package_site"
	if p.Blog {
		table = "blog_package_site"
	}
	states := map[string]map[string]string{}
	rows, err := p.DB.Query(ctx, "SELECT package,data FROM "+table+" WHERE package=ANY($1::text[])", ids)
	if err != nil {
		return nil
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var state map[string]string
		if rows.Scan(&id, &state) != nil {
			return nil
		}
		states[id] = state
	}
	if rows.Err() != nil {
		return nil
	}
	var out []template.HTML
	in := p.input("widget", lang)
	in["view"] = view
	total := 0
	for _, id := range ids {
		prog := packs[id].program
		res, e := prog.run(in, nil, states[id])
		if e != nil || res.save || decision(res.meta["decision"]) != 0 {
			continue
		}
		var html boundedHTML
		model := M{"Widget": true, "View": res.view, "Language": lang, "Base": p.Prefix + "/x/" + id}
		if prog.page.Execute(&html, model) != nil || html.Len() > 32<<10 || total+html.Len() > 128<<10 {
			continue
		}
		total += html.Len()
		out = append(out, template.HTML(html.String()))
	}
	return out
}
