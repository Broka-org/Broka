package forum

import (
	"broka/internal/platform"
	"broka/web"
	"fmt"
	"html/template"
	"strings"
	"unicode/utf8"
)

func markdown(s string) template.HTML { return platform.Markdown(s) }
func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "…"
}

// PackageTemplates supplies a pristine host template for the offline release validator.
func PackageTemplates() *template.Template {
	f := template.FuncMap{
		"ico": func(s string) template.HTML {
			return template.HTML(`<svg width="20" height="20" class="icon" aria-hidden="true"><use href="/static/icons.svg#` + template.HTMLEscapeString(s) + `"></use></svg>`)
		},
		"T": platform.Display.T, "N": platform.Display.Number, "ago": platform.Display.Ago, "inc": func(v int) int { return v + 1 }, "initial": func(s string) string {
			if s == "" {
				return "?"
			}
			return string([]rune(s)[0])
		},
		"url": queryURL, "markdown": markdown, "clip": clip,
		"compact": func(en platform.Display, n int64) string {
			if n >= 1000 {
				return en.Number(strings.TrimSuffix(fmt.Sprintf("%.1f", float64(n)/1000), ".0") + "k")
			}
			return en.Number(n)
		},
		"list": func(a ...any) []any { return a }, "avatars": func() []int { return []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14} },
	}
	return template.Must(template.New("base").Funcs(f).ParseFS(web.FS, "templates/*.html"))
}
