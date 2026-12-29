package library

import (
	"encoding/hex"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

func CDN() (string, []byte) {
	base := strings.TrimSuffix(os.Getenv("BROKA_CDN_ORIGIN"), "/")
	u, e := url.Parse(base)
	if e != nil || u.Scheme != "https" || u.User != nil || !host.MatchString(u.Host) || u.Path != "" || u.Fragment != "" || u.RawQuery != "" {
		return "", nil
	}
	k, e := hex.DecodeString(os.Getenv("BROKA_CDN_KEY"))
	if e != nil || len(k) != 32 {
		return "", nil
	}
	return base, k
}
func downloadURL(id string) string {
	if !uuid.MatchString(id) {
		return ""
	}
	base, key := CDN()
	if base == "" {
		return Storage().signed("GET", id, nil)
	}
	expires := strconv.FormatInt(time.Now().Unix()+90, 10)
	path := "/broka/" + id
	sig := mac(key, "v1\n"+base+path+"\n"+expires)
	return base + path + "?e=" + expires + "&s=" + hex.EncodeToString(sig)
}
