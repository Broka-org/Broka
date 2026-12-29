// Package exchange defines the versioned, narrowly scoped Forum-Blog contract.
package exchange

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const Path = "/api/v1/ecosystem/blog"

type Article struct {
	Key      string `json:"key"`
	Revision int64  `json:"revision"`
	Slug     string `json:"slug"`
	Title    string `json:"title"`
	Summary  string `json:"summary"`
	Withdraw bool   `json:"withdraw"`
}
type Result struct {
	Topic   int64 `json:"topic"`
	Replies int   `json:"replies"`
}

var Slug = regexp.MustCompile(`^[\pL\pN][\pL\pN_-]{0,119}$`)
var keyPattern = regexp.MustCompile(`^[a-f0-9]{32}$`)

func (a Article) Valid() bool {
	return keyPattern.MatchString(a.Key) && a.Revision > 0 && (a.Withdraw || (Slug.MatchString(a.Slug) && strings.TrimSpace(a.Title) != "" && len([]rune(a.Title)) <= 180 && len([]rune(a.Summary)) <= 420 && !strings.ContainsRune(a.Title+a.Summary, 0)))
}
func SafeURL(base string) bool {
	u, e := url.Parse(base)
	if e != nil || u.User != nil || u.Hostname() == "" || u.RawQuery != "" || u.Fragment != "" || strings.ContainsAny(base, "()\n\r<> ") {
		return false
	}
	return u.Scheme == "https" || (u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1"))
}
func mac(key, ts string, b []byte) []byte {
	h := hmac.New(sha256.New, []byte(key))
	fmt.Fprintf(h, "broka.blog.v1\n%s\n", ts)
	h.Write(b)
	return h.Sum(nil)
}
func Sign(req *http.Request, key string, b []byte) {
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	req.Header.Set("X-Broka-Time", ts)
	req.Header.Set("X-Broka-Signature", hex.EncodeToString(mac(key, ts, b)))
	req.Header.Set("Content-Type", "application/json")
}
func Verify(req *http.Request, key string, b []byte) bool {
	ts := req.Header.Get("X-Broka-Time")
	t, e := strconv.ParseInt(ts, 10, 64)
	now := time.Now().Unix()
	if len(key) < 32 || e != nil || t > now+300 || t < now-300 {
		return false
	}
	sig, e := hex.DecodeString(req.Header.Get("X-Broka-Signature"))
	return e == nil && hmac.Equal(sig, mac(key, ts, b))
}
