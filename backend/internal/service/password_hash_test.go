package service

import (
	"encoding/base64"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/bcrypt"
)

func TestVerifyPasswordHashAcceptsNewAPIArgon2id(t *testing.T) {
	password := "migrated-password-密码-123"
	hash := newAPIArgon2idTestHash(password, strings.Repeat("A", newAPIArgon2idSaltBytes))

	require.True(t, verifyPasswordHash(password, hash))
	require.False(t, verifyPasswordHash(password+"-wrong", hash))
	require.True(t, (&User{PasswordHash: hash}).CheckPassword(password))
	require.True(t, (&AuthService{}).CheckPassword(password, hash))
}

func TestVerifyPasswordHashKeepsBcryptCompatibility(t *testing.T) {
	password := "legacy-bcrypt-password"
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	require.NoError(t, err)

	require.True(t, verifyPasswordHash(password, string(hash)))
	require.False(t, verifyPasswordHash(password+"-wrong", string(hash)))
}

func TestVerifyNewAPIArgon2idPasswordRejectsMalformedHashes(t *testing.T) {
	password := "migrated-password"
	hash := newAPIArgon2idTestHash(password, strings.Repeat("B", newAPIArgon2idSaltBytes))
	parts := strings.Split(hash, "$")
	paddedSalt := strings.Join([]string{parts[0], parts[1], parts[2], parts[3], parts[4] + "=", parts[5]}, "$")

	tests := map[string]struct {
		password string
		hash     string
	}{
		"wrong version":    {password: password, hash: strings.Replace(hash, "$v=19$", "$v=18$", 1)},
		"wrong parameters": {password: password, hash: strings.Replace(hash, newAPIArgon2idParameters, "m=65536,t=3,p=2", 1)},
		"wrong salt length": {password: password, hash: fmt.Sprintf("$argon2id$v=19$m=19456,t=2,p=1$%s$%s",
			base64.RawStdEncoding.EncodeToString([]byte("short")),
			base64.RawStdEncoding.EncodeToString(make([]byte, newAPIArgon2idKeyBytes)))},
		"wrong key length": {password: password, hash: fmt.Sprintf("$argon2id$v=19$m=19456,t=2,p=1$%s$%s",
			base64.RawStdEncoding.EncodeToString([]byte(strings.Repeat("C", newAPIArgon2idSaltBytes))),
			base64.RawStdEncoding.EncodeToString(make([]byte, newAPIArgon2idKeyBytes-1)))},
		"padded base64":           {password: password, hash: paddedSalt},
		"too long encoded hash":   {password: password, hash: hash + strings.Repeat("x", newAPIArgon2idMaxEncodedBytes)},
		"too long password":       {password: strings.Repeat("p", newAPIArgon2idMaxPasswordBytes+1), hash: hash},
		"argon2i is not accepted": {password: password, hash: strings.Replace(hash, "$argon2id$", "$argon2i$", 1)},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			require.False(t, verifyPasswordHash(test.password, test.hash))
		})
	}
}

func newAPIArgon2idTestHash(password, saltText string) string {
	salt := []byte(saltText)
	key := argon2.IDKey([]byte(password), salt, 2, 19456, 1, newAPIArgon2idKeyBytes)
	return fmt.Sprintf(
		"$argon2id$v=19$m=19456,t=2,p=1$%s$%s",
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key),
	)
}
