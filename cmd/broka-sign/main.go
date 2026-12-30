// Command broka-sign validates and signs release manifests offline.
package main

import (
	"broka/internal/catalog"
	"broka/internal/forum"
	"broka/internal/library"

	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"

	"encoding/hex"

	"flag"
	"fmt"

	"log"

	"os"
	"path/filepath"

	"strings"
)

var dir = flag.String("dir", "release", "public release directory")
var bin = flag.String("bin", "bin", "directory with linux amd64 executables")
var packs = flag.String("packages", "packages", "directory of reviewed packages")
var version = flag.Int64("version", 0, "monotonically increasing release number")
var mode = flag.String("mode", "check", "check, keygen, installer, programs, packages or publish")
var seed = flag.String("seed", "", "offline signing seed file (outside release)")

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
	for _, p := range []library.Panel{{Templates: f}, {Templates: f, Standalone: true}} {
		check(p.ValidatePackages(items, files))
	}
	return items, files
}
func publish() {
	key, e := hex.DecodeString(strings.TrimSpace(string(read(*seed))))
	check(e)
	x := catalog.Index{Version: *version}
	var payloads map[string][]byte
	if *mode != "programs" && *mode != "installer" {
		x.Items, payloads = review()
		for _, id := range []string{"forum-engine"} {
			x.Items = append(x.Items, catalog.Item{ID: id, File: id + "-linux-amd64", Kind: "runtime", Name: "پردازشگر افزونه‌ها", English: "Extension runtime"})
		}
	}
	if *mode == "installer" {
		x.Items = append(x.Items, catalog.Item{ID: "brokaver", File: "brokaver-linux-amd64", Kind: "program", Name: "بروکاور مستقل", English: "Standalone Brokaver"})
	} else if *mode != "packages" {
		for _, a := range [][3]string{{"broka", "بروکا", "Broka"}, {"broka-setup", "بروکاور", "Brokaver"}, {"convert", "مبدل", "Converter"}} {
			x.Items = append(x.Items, catalog.Item{ID: a[0], Name: a[1], English: a[2], Kind: "program", File: a[0] + "-linux-amd64"})
		}
	}
	check(os.Mkdir(*dir, 0755))
	for n, i := range x.Items {
		b := payloads[i.ID]
		if i.Kind == "program" || i.Kind == "runtime" {
			binary := i.ID
			if *mode == "installer" {
				binary = "broka-setup"
			}
			b = read(filepath.Join(*bin, binary))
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
	case "publish", "installer", "programs", "packages":
		publish()
		return
	default:
		log.Fatal("use -mode check, keygen, installer, programs, packages or publish")
	}
}
