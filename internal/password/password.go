// Package password handles the dashboard's Argon2id verifier.
package password

import (
	"bytes"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

// RFC 9106, second recommended profile. Only accept this profile: never
// allocate memory or start workers based on unvalidated PHC parameters.
const (
	memory   = 64 * 1024
	passes   = 3
	lanes    = 4
	saltSize = 16
	keySize  = 32
	maxBytes = 1024
)

var (
	prefix   = fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$", argon2.Version, memory, passes, lanes)
	encoding = base64.RawStdEncoding.Strict()
)

func Hash(plain []byte) (string, error) {
	if len(plain) < 16 || len(plain) > maxBytes || !utf8.Valid(plain) || bytes.ContainsAny(plain, "\x00\r\n") {
		return "", errors.New("use a single UTF-8 password of 16–1024 bytes")
	}
	salt := make([]byte, saltSize)
	rand.Read(salt)
	key := argon2.IDKey(plain, salt, passes, memory, lanes, keySize)
	return prefix + encoding.EncodeToString(salt) + "$" + encoding.EncodeToString(key), nil
}

func parse(encoded string) (salt, key []byte, ok bool) {
	body, ok := strings.CutPrefix(encoded, prefix)
	s, k, found := strings.Cut(body, "$")
	if !ok || !found || len(s) != encoding.EncodedLen(saltSize) || len(k) != encoding.EncodedLen(keySize) {
		return nil, nil, false
	}
	salt, err1 := encoding.DecodeString(s)
	key, err2 := encoding.DecodeString(k)
	return salt, key, err1 == nil && err2 == nil && len(salt) == saltSize && len(key) == keySize
}

func Valid(encoded string) bool {
	_, _, ok := parse(encoded)
	return ok
}

func Verify(encoded string, plain []byte) bool {
	salt, key, ok := parse(encoded)
	if !ok || len(plain) > maxBytes {
		return false
	}
	actual := argon2.IDKey(plain, salt, passes, memory, lanes, keySize)
	return subtle.ConstantTimeCompare(actual, key) == 1
}
