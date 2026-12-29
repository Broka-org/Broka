// Broka Hub publishes a read-only, signed distribution. Signing runs offline.
package main

import (
	"broka/internal/blog"
	"broka/internal/catalog"
	"broka/internal/forum"
	"broka/internal/library"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"

	"flag"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"

	"strings"
	"time"
)

//go:embed site.html
var site string
var dir = flag.String("dir", "release", "public release directory")
var bin = flag.String("bin", "bin", "directory with linux amd64 executables")
var packs = flag.String("packages", "packages", "directory of reviewed packages")
var version = flag.Int64("version", 0, "monotonically increasing release number")
var mode = flag.String("mode", "serve", "serve, check, keygen, programs, packages or publish")
var seed = flag.String("seed", "", "offline signing seed file (outside release)")
var addr = flag.String("listen", "127.0.0.1:3010", "listen address")

func check(e error) {
	if e != nil {
		log.Fatal(e)
	}
}
func read(f string) []byte { b, e := os.ReadFile(f); check(e); return b }
func review() ([]catalog.Item, map[string][]byte) {
	items, files, e := catalog.Build(*packs)
	check(e)
	f := forum.PackageTemplates()
	b, e := blog.PackageTemplates()
	check(e)
	for _, p := range []library.Panel{{Templates: f}, {Templates: f, Standalone: true}, {Templates: b, Blog: true}} {
		check(p.ValidatePackages(items, files))
	}
	return items, files
}
func publish() {
	key, e := hex.DecodeString(strings.TrimSpace(string(read(*seed))))
	check(e)
	x := catalog.Index{Version: *version}
	var payloads map[string][]byte
	if *mode != "programs" {
		x.Items, payloads = review()
	}
	if *mode != "packages" {
		for _, a := range [][3]string{{"broka", "انجمن", "Forum"}, {"blog", "وبلاگ", "Blog"}, {"brokalab", "آزمایشگاه", "Lab"}, {"broka-setup", "نصب‌کننده", "Installer"}, {"convert", "مبدل", "Converter"}, {"broka-hub", "مرکز بسته‌ها", "Broka Hub"}} {
			x.Items = append(x.Items, catalog.Item{ID: a[0], Name: a[1], English: a[2], Kind: "program", File: a[0] + "-linux-amd64"})
		}
	}
	check(os.Mkdir(*dir, 0755))
	for n, i := range x.Items {
		b := payloads[i.ID]
		if i.Kind == "program" {
			b = read(filepath.Join(*bin, i.ID))
		}
		x.Items[n].Bytes = int64(len(b))
		x.Items[n].SHA256 = fmt.Sprintf("%x", sha256.Sum256(b))
		check(os.WriteFile(filepath.Join(*dir, i.File), b, 0644))
	}
	doc, e := catalog.Sign(x, key)
	check(e)
	_, e = catalog.Decode(doc, catalog.Key())
	check(e)
	check(os.WriteFile(filepath.Join(*dir, "catalog.json"), doc, 0644))
}
func link(k string) string {
	u, e := url.Parse(os.Getenv(k))
	if e == nil && u.Scheme == "https" && u.Host != "" && u.User == nil {
		return u.String()
	}
	return ""
}
func main() {
	flag.Parse()
	switch *mode {
	case "check":
		items, _ := review()
		fmt.Printf("%d packages verified\n", len(items))
		return
	case "keygen":
		pub, key, e := ed25519.GenerateKey(rand.Reader)
		check(e)
		f, e := os.OpenFile(*seed, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		check(e)
		_, e = fmt.Fprintf(f, "%x", key.Seed())
		check(e)
		check(f.Close())
		fmt.Printf("%x\n", []byte(pub))
		return
	case "publish", "programs", "packages":
		publish()
		return
	case "serve":
	default:
		log.Fatal("unknown mode")
	}
	root, e := filepath.Abs(*dir)
	check(e)
	x, e := catalog.Load(context.Background(), root, catalog.Key())
	check(e)
	files := map[string]bool{"catalog.json": true}
	for _, i := range x.Items {
		_, e = i.Get(context.Background(), root)
		check(e)
		files[i.File] = true
	}
	page := template.Must(template.New("hub").Parse(site))
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'")
		if r.URL.Path == "/" {
			lang := r.URL.Query().Get("lang") == "en"
			filter := r.URL.Query().Get("kind")
			items := []catalog.Item{}
			for _, i := range x.Items {
				if filter == "" || filter == i.Kind {
					items = append(items, i)
				}
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			if err := page.Execute(w, map[string]any{"EN": lang, "Items": items, "Filter": filter, "Version": x.Version, "Key": catalog.Key(), "Repo": link("BROKA_REPOSITORY"), "Messenger": link("BROKA_MESSENGER_SITE")}); err != nil {
				log.Print(err)
			}
			return
		}
		f := strings.TrimPrefix(r.URL.Path, "/")
		if !files[f] {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Disposition", "attachment; filename="+f)
		w.Header().Set("Content-Type", "application/octet-stream")
		http.ServeFile(w, r, filepath.Join(root, f))
	})
	s := http.Server{Addr: *addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second, WriteTimeout: 2 * time.Minute}
	log.Fatal(s.ListenAndServe())
}
