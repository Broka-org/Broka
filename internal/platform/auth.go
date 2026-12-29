package platform

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"

	"net/mail"

	"regexp"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

var slots = make(chan struct{}, 4)
var ValidName = regexp.MustCompile(`^[\pL\pN_][\pL\pN_.\x{200c} -]{1,39}$`)

func Hash(pass string) string {
	slots <- struct{}{}
	defer func() { <-slots }()
	salt := make([]byte, 16)
	_, e := rand.Read(salt)
	if e != nil {
		panic(e)
	}
	return "a1." + base64.RawStdEncoding.EncodeToString(append(salt, argon2.IDKey([]byte(pass), salt, 3, 64*1024, 2, 32)...))
}
func Verify(pass, encoded string) bool {
	slots <- struct{}{}
	defer func() { <-slots }()
	raw, err := base64.RawStdEncoding.DecodeString(strings.TrimPrefix(encoded, "a1."))
	ok := strings.HasPrefix(encoded, "a1.") && len(raw) == 48 && err == nil
	if !ok {
		raw = make([]byte, 48)
	}
	h := argon2.IDKey([]byte(pass), raw[:16], 3, 64*1024, 2, 32)
	return subtle.ConstantTimeCompare(h, raw[16:]) == 1 && ok
}
func ValidPassword(s string) bool { return utf8.RuneCountInString(s) >= 10 && len(s) <= 256 }
func ValidAccount(name, email string) bool {
	a, e := mail.ParseAddress(email)
	return e == nil && a.Address == email && len(email) <= 254 && ValidName.MatchString(name)
}
