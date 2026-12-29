// Package platform contains UI, formatting and identity primitives shared by
// the independent Broka applications. It has no database or HTTP server state.
package platform

import (
	"cmp"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	_ "time/tzdata"
)

type Pack struct {
	Code, Name, Dir string
	Messages        map[string]string
}

var Packs = map[string]Pack{
	"fa": {Code: "fa", Name: "فارسی", Dir: "rtl"},
	"en": {Code: "en", Name: "English", Dir: "ltr"},
}
var tag = regexp.MustCompile(`^[a-z]{2,3}(-[A-Za-z0-9]{2,8})*$`)

// LoadPacks is called once, before serving. Packs contain plain text only.
func LoadPacks(dir string) error {
	if dir == "" {
		return nil
	}
	if _, e := os.Stat(dir); e != nil {
		return e
	}
	files, e := filepath.Glob(filepath.Join(dir, "*.json"))
	if e != nil {
		return e
	}
	for _, path := range files {
		b, e := os.ReadFile(path)
		if e != nil {
			return e
		}
		var p Pack
		if len(b) > 2<<20 || json.Unmarshal(b, &p) != nil || !tag.MatchString(p.Code) || len(p.Code) > 30 || p.Name == "" || (p.Dir != "rtl" && p.Dir != "ltr") || Packs[p.Code].Name != "" {
			return fmt.Errorf("invalid or duplicate language file %s", filepath.Base(path))
		}
		Packs[p.Code] = p
	}
	return nil
}

type Display struct {
	Labels   map[string]any       `json:"-"`
	Styles   map[string][2]string `json:"-"`
	Layout   string               `json:"layout,omitempty"`
	Code     string               `json:"lang,omitempty"`
	Calendar string               `json:"calendar,omitempty"`
	Zone     string               `json:"zone,omitempty"`
	Theme    string               `json:"theme,omitempty"`
	Size     string               `json:"size,omitempty"`
	Accent   string               `json:"accent,omitempty"`
	Density  string               `json:"density,omitempty"`
}

func (s Display) Dir() string                { return Packs[s.Code].Dir }
func (s Display) Name() string               { return Packs[s.Code].Name }
func (s Display) Languages() map[string]Pack { return Packs }
func (s *Display) Configure(c map[string]any) {
	s.Labels, _ = c["interface_labels"].(map[string]any)
	s.Styles, _ = c["_styles"].(map[string][2]string)
	if _, ok := s.Styles[s.Layout]; !ok {
		s.Layout = "modern"
		if _, ok := s.Styles["modern"]; !ok {
			s.Layout = ""
			for id := range s.Styles {
				if s.Layout == "" || id < s.Layout {
					s.Layout = id
				}
			}
		}
	}
}

var layoutID = regexp.MustCompile("^[a-z][a-z0-9-]{0,39}$")

func (s Display) T(fa, en string) string {
	if v, ok := s.Labels[s.Code+"."+en].(string); ok && v != "" {
		return v
	}
	if s.Code == "fa" || s.Code == "" {
		return fa
	}
	if v := Packs[s.Code].Messages[en]; v != "" {
		return v
	}
	return en
}
func (s Display) Number(n any) string {
	str := fmt.Sprint(n)
	if s.Code != "fa" && s.Code != "ar" {
		return str
	}
	base := '۰'
	if s.Code == "ar" {
		base = '٠'
	}
	return strings.Map(func(c rune) rune {
		if c >= '0' && c <= '9' {
			return c - '0' + base
		}
		return c
	}, str)
}
func of(v, choices string) bool {
	return v == "" || strings.Contains(" "+choices+" ", " "+v+" ") && !strings.Contains(v, " ")
}

// Zone data is immutable after load. Bound the shared map and never retain
// invalid input or per-user display settings in it.
var zones = struct {
	sync.RWMutex
	byName map[string]*time.Location
}{byName: map[string]*time.Location{"UTC": time.UTC}}

func location(name string) (*time.Location, error) {
	zones.RLock()
	z := zones.byName[name]
	zones.RUnlock()
	if z != nil {
		return z, nil
	}
	z, err := time.LoadLocation(name)
	if err == nil {
		zones.Lock()
		if len(zones.byName) < 1024 {
			zones.byName[name] = z
		}
		zones.Unlock()
	}
	return z, err
}
func (s Display) Valid() bool {
	if s.Zone != "" {
		if len(s.Zone) > 64 || s.Zone == "Local" {
			return false
		}
		if _, err := location(s.Zone); err != nil {
			return false
		}
	}
	return (s.Code == "" || Packs[s.Code].Code != "") && of(s.Calendar, "persian gregory") && of(s.Theme, "light dark system") && of(s.Size, "normal large small") && of(s.Accent, "purple blue teal rose") && of(s.Density, "compact normal") && (s.Layout == "" || layoutID.MatchString(s.Layout))
}
func (s Display) JSON() string   { b, _ := json.Marshal(s); return string(b) }
func (s Display) Cookie() string { return base64.RawURLEncoding.EncodeToString([]byte(s.JSON())) }
func FromCookie(v string) Display {
	b, _ := base64.RawURLEncoding.DecodeString(v)
	return Parse(string(b))
}
func Parse(v string) Display {
	var d Display
	if v == "" || v == "{}" || len(v) > 1024 || json.Unmarshal([]byte(v), &d) != nil || !d.Valid() {
		return Display{}
	}
	return d
}
func Form(r *http.Request) Display {
	f := r.PostFormValue
	return Display{nil, nil, f("layout"), f("lang"), f("calendar"), strings.TrimSpace(f("zone")), f("theme"), f("size"), f("accent"), f("density")}
}
func Resolve(site, personal Display) Display {
	if !site.Valid() {
		site = Display{}
	}
	if personal.Valid() {
		site.Layout = cmp.Or(personal.Layout, site.Layout)
		site.Code = cmp.Or(personal.Code, site.Code)
		site.Calendar = cmp.Or(personal.Calendar, site.Calendar)
		site.Zone = cmp.Or(personal.Zone, site.Zone)
		site.Theme = cmp.Or(personal.Theme, site.Theme)
		site.Size = cmp.Or(personal.Size, site.Size)
		site.Accent = cmp.Or(personal.Accent, site.Accent)
		site.Density = cmp.Or(personal.Density, site.Density)
	}
	if site.Layout == "" {
		site.Layout = "modern"
	}
	if site.Code == "" {
		site.Code = "fa"
	}
	if site.Zone == "" {
		site.Zone = "Asia/Tehran"
	}
	if site.Calendar == "" {
		site.Calendar = "gregory"
		if site.Code == "fa" {
			site.Calendar = "persian"
		}
	}
	if site.Theme == "" {
		site.Theme = "dark"
	}
	if site.Size == "" {
		site.Size = "normal"
	}
	if site.Accent == "" {
		site.Accent = "purple"
	}
	if site.Density == "" {
		site.Density = "normal"
	}
	return site
}

// The modern Solar Hijri calendar follows the Jalali March equinox break
// periods described by K. M. Borkowski (1996). All stored times stay in UTC.
func march(j int) int {
	breaks := []int{-61, 9, 38, 199, 426, 686, 756, 818, 1111, 1181, 1210, 1635, 2060, 2097, 2192, 2262, 2324, 2394, 2456, 3178}
	leap, prev := -14, breaks[0]
	for _, end := range breaks[1:] {
		span := end - prev
		if j < end {
			n := j - prev
			leap += n/33*8 + (n%33+3)/4
			if span%33 == 4 && span-n == 4 {
				leap++
			}
			break
		}
		leap += span/33*8 + span%33/4
		prev = end
	}
	g := j + 621
	return 20 + leap - (g/4 - (g/100+1)*3/4 - 150)
}
func Persian(t time.Time) (int, int, int) {
	y, m, d := t.Date()
	day := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	j := y - 621
	first := func(j int) time.Time { return time.Date(j+621, time.March, march(j), 0, 0, 0, 0, time.UTC) }
	if day.Before(first(j)) {
		j--
	}
	n := int(day.Sub(first(j)) / (24 * time.Hour))
	if n < 186 {
		return j, 1 + n/31, n%31 + 1
	}
	return j, 7 + (n-186)/30, (n-186)%30 + 1
}
func (s Display) Date(t time.Time) string {
	z, e := location(s.Zone)
	if e == nil {
		t = t.In(z)
	}
	return s.localDate(t)
}
func (s Display) localDate(t time.Time) string {
	if s.Calendar == "persian" && t.Year() > 561 && t.Year() < 3799 {
		y, m, d := Persian(t)
		return s.Number(fmt.Sprintf("%04d/%02d/%02d", y, m, d))
	}
	return s.Number(t.Format("2006-01-02"))
}
func (s Display) Stamp(t time.Time) string {
	z, e := location(s.Zone)
	if e == nil {
		t = t.In(z)
	}
	return s.localDate(t) + " · " + s.Number(t.Format("15:04"))
}
func (s Display) Ago(t time.Time) string {
	diff := time.Since(t)
	if diff < time.Minute {
		return s.T("همین حالا", "just now")
	}
	for _, u := range []struct {
		d      time.Duration
		fa, en string
	}{{365 * 24 * time.Hour, "سال", "y"}, {30 * 24 * time.Hour, "ماه", "mo"}, {24 * time.Hour, "روز", "d"}, {time.Hour, "ساعت", "h"}, {time.Minute, "دقیقه", "m"}} {
		if diff >= u.d {
			return s.Number(int(diff/u.d)) + s.T(" "+u.fa+" پیش", u.en+" ago")
		}
	}
	return s.Date(t)
}
