package service

import (
	"crypto/subtle"
	"encoding/base64"
	"strings"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/bcrypt"
)

// New API uses this exact Argon2id PHC-like format for account passwords:
// $argon2id$v=19$m=19456,t=2,p=1$<raw-base64 16-byte salt>$<raw-base64 32-byte key>
//
// Keep the accepted parameters and encoded length bounded.  Besides matching
// New API's verifier, this prevents an imported, attacker-controlled hash from
// selecting an unexpectedly expensive Argon2 configuration.
const (
	newAPIArgon2idPrefix           = "$argon2id$"
	newAPIArgon2idVersion          = "v=19"
	newAPIArgon2idParameters       = "m=19456,t=2,p=1"
	newAPIArgon2idMaxEncodedBytes  = 256
	newAPIArgon2idMaxPasswordBytes = 128 * 4 // New API's verifier limit (UTF-8 worst case).
	newAPIArgon2idTime             = 2
	newAPIArgon2idMemoryKiB        = 19456
	newAPIArgon2idThreads          = 1
	newAPIArgon2idSaltBytes        = 16
	newAPIArgon2idKeyBytes         = 32
)

// verifyPasswordHash accepts Sub2API's bcrypt hashes and the Argon2id hashes
// emitted by current New API releases.  It deliberately does not rewrite a
// successful Argon2id hash: retaining the source hash keeps migration and
// rollback lossless.  Password reset/change paths continue to issue fresh
// Sub2API bcrypt hashes through HashPassword/SetPassword.
func verifyPasswordHash(password, encodedHash string) bool {
	if strings.HasPrefix(encodedHash, newAPIArgon2idPrefix) {
		return verifyNewAPIArgon2idPassword(password, encodedHash)
	}
	return bcrypt.CompareHashAndPassword([]byte(encodedHash), []byte(password)) == nil
}

// verifyNewAPIArgon2idPassword mirrors New API's account_password.go verifier.
// Only the parameters currently emitted by New API are accepted; malformed or
// future variants fail closed instead of being interpreted heuristically.
func verifyNewAPIArgon2idPassword(password, encoded string) bool {
	if len(password) > newAPIArgon2idMaxPasswordBytes || len(encoded) > newAPIArgon2idMaxEncodedBytes {
		return false
	}

	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" ||
		parts[2] != newAPIArgon2idVersion || parts[3] != newAPIArgon2idParameters {
		return false
	}

	decoder := base64.RawStdEncoding.Strict()
	salt, err := decoder.DecodeString(parts[4])
	if err != nil || len(salt) != newAPIArgon2idSaltBytes {
		return false
	}
	expected, err := decoder.DecodeString(parts[5])
	if err != nil || len(expected) != newAPIArgon2idKeyBytes {
		return false
	}

	actual := argon2.IDKey(
		[]byte(password),
		salt,
		newAPIArgon2idTime,
		newAPIArgon2idMemoryKiB,
		newAPIArgon2idThreads,
		newAPIArgon2idKeyBytes,
	)
	return subtle.ConstantTimeCompare(actual, expected) == 1
}
