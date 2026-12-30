package library

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
)

var validSegment = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9._-]{0,128}$")
var host = regexp.MustCompile("^[a-zA-Z0-9.-]+(:[0-9]{1,5})?$")

type Cloud struct{ Endpoint, Bucket, Region, Access, Secret string }

func Storage() Cloud {
	return Cloud{strings.TrimRight(os.Getenv("BROKA_S3_ENDPOINT"), "/"), os.Getenv("BROKA_S3_BUCKET"), os.Getenv("BROKA_S3_REGION"), os.Getenv("BROKA_S3_ID"), os.Getenv("BROKA_S3_SECRET")}
}
func (c Cloud) Ready() bool {
	u, e := url.Parse(c.Endpoint)
	return e == nil && u.Scheme == "https" && host.MatchString(u.Host) && u.User == nil && u.Path == "" && u.RawQuery == "" && u.Fragment == "" && validSegment.MatchString(c.Bucket) && validSegment.MatchString(c.Region) && validSegment.MatchString(c.Access) && c.Secret != ""
}
func Remote(s string) bool {
	u, e := url.Parse(s)
	if e != nil || u.User != nil || u.Scheme != "https" || !host.MatchString(u.Host) || u.Fragment != "" {
		return false
	}
	for _, v := range strings.Split(os.Getenv("BROKA_MEDIA_HOSTS"), ",") {
		if strings.EqualFold(strings.TrimSpace(v), u.Host) {
			return true
		}
	}
	return false
}
func Policy() string {
	s := "media-src 'self' blob:"
	if origin, _ := CDN(); origin != "" {
		s += " " + origin
	}
	if c := Storage(); c.Ready() {
		s += " " + c.Endpoint
	}
	for _, v := range strings.Split(os.Getenv("BROKA_MEDIA_HOSTS"), ",") {
		v = strings.TrimSpace(v)
		if host.MatchString(v) {
			s += " https://" + v
		}
	}
	return s + "; "
}
func sum(b []byte) string { d := sha256.Sum256(b); return hex.EncodeToString(d[:]) }
func mac(k []byte, v string) []byte {
	m := hmac.New(sha256.New, k)
	m.Write([]byte(v))
	return m.Sum(nil)
}

// Path-style S3 API, signed GETs expire quickly. PUT and DELETE never reach clients.
func (c Cloud) signed(method, id string, body []byte) string {
	if !c.Ready() || !validSegment.MatchString(id) {
		return ""
	}
	t := time.Now().UTC().Format("20060102T150405Z")
	date := t[:8]
	scope := date + "/" + c.Region + "/s3/aws4_request"
	uri := "/" + c.Bucket + "/broka/" + id
	q := url.Values{"X-Amz-Algorithm": {"AWS4-HMAC-SHA256"}, "X-Amz-Credential": {c.Access + "/" + scope}, "X-Amz-Date": {t}, "X-Amz-Expires": {"90"}, "X-Amz-SignedHeaders": {"host"}}
	canonical := method + "\n" + uri + "\n" + q.Encode() + "\nhost:" + strings.TrimPrefix(c.Endpoint, "https://") + "\n\nhost\nUNSIGNED-PAYLOAD"
	key := mac(mac(mac(mac([]byte("AWS4"+c.Secret), date), c.Region), "s3"), "aws4_request")
	sig := mac(key, "AWS4-HMAC-SHA256\n"+t+"\n"+scope+"\n"+sum([]byte(canonical)))
	return c.Endpoint + uri + "?" + q.Encode() + "&X-Amz-Signature=" + hex.EncodeToString(sig)
}
func (c Cloud) change(ctx context.Context, method, id, mime string, b []byte) error {
	req, e := http.NewRequestWithContext(ctx, method, c.signed(method, id, b), bytes.NewReader(b))
	if e != nil {
		return e
	}
	if mime != "" {
		req.Header.Set("Content-Type", mime)
		req.Header.Set("Cache-Control", "private, no-store")
	}
	client := http.Client{Timeout: 25 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, e := client.Do(req)
	if e != nil {
		return errors.New("storage unavailable")
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return errors.New("storage refused request")
	}
	return nil
}

func (c Cloud) PutAsset(ctx context.Context, key, mime string, b []byte) error {
	return c.change(ctx, "PUT", key, mime, b)
}
func (c Cloud) GetAsset(ctx context.Context, key, partial string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", c.signed("GET", key, nil), nil)
	if err != nil {
		return nil, err
	}
	if partial != "" && !strings.Contains(partial, ",") {
		req.Header.Set("Range", partial)
	}
	client := http.Client{Timeout: 40 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return client.Do(req)
}
