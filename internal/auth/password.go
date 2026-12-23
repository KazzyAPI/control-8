// Package auth holds passwords, static tokens, sessions and principal resolution (05).
package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
)

// The cost of a new hash, and the most a configured one may ask for.
const (
	argonMemory  = 64 * 1024
	argonTime    = 3
	argonThreads = 2
	argonKey     = 32

	maxArgonMemory = 1 << 20
	maxArgonTime   = 64
	maxArgonKey    = 128
)

// HashPassword returns an argon2id PHC string (AUTH-015).
func HashPassword(pw string) string {
	salt := []byte(rand.Text())
	k := argon2.IDKey([]byte(pw), salt, argonTime, argonMemory, argonThreads, argonKey)
	e := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=19$m=%d,t=%d,p=%d$%s$%s", argonMemory, argonTime, argonThreads, e.EncodeToString(salt), e.EncodeToString(k))
}

// VerifyPassword checks pw against a PHC string of the form $argon2id$v=19$m=,t=,p=$salt$key. A malformed hash fails like a wrong
// password.
func VerifyPassword(phc, pw string) bool {
	p := strings.Split(phc, "$")
	if len(p) != 6 || p[1] != "argon2id" {
		return false
	}
	var m, t uint32
	var par uint8
	if _, err := fmt.Sscanf(p[3], "m=%d,t=%d,p=%d", &m, &t, &par); err != nil || m == 0 || t == 0 || par == 0 || m > maxArgonMemory || t > maxArgonTime {
		return false
	}
	salt, e1 := base64.RawStdEncoding.DecodeString(p[4])
	want, e2 := base64.RawStdEncoding.DecodeString(p[5])
	if e1 != nil || e2 != nil || len(want) == 0 || len(want) > maxArgonKey {
		return false
	}
	got := argon2.IDKey([]byte(pw), salt, t, m, par, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}
