package exchange

import (
	"net/url"
	"strings"
)

func SafeURL(base string) bool {
	u, e := url.Parse(base)
	if e != nil || u.User != nil || u.Hostname() == "" || u.RawQuery != "" || u.Fragment != "" || strings.ContainsAny(base, "()\n\r<> ") {
		return false
	}
	return u.Scheme == "https" || (u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1"))
}
