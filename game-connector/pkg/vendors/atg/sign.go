package atg

import (
	"crypto/md5"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strings"

	"oa.98ent.com/p9/game-connector/pkg/util/crypto"
)

// normalize pads with '0' to 16 bytes, or cuts to 16 (ATG's V2 rules for both key and iv).
func normalize(s string) string {
	if len(s) >= 16 {
		return s[:16]
	}
	return s + strings.Repeat("0", 16-len(s))
}

// Token is md5(iv + timestamp + data) as lowercase hex, where iv is the raw operator name.
func Token(iv, timestamp, data string) string {
	sum := md5.Sum([]byte(iv + timestamp + data))
	return hex.EncodeToString(sum[:])
}

// VerifyToken checks a callback's token header in constant time (case-insensitive hex, like the legacy gateway).
func VerifyToken(iv, timestamp, data, token string) bool {
	if token == "" || timestamp == "" || data == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(Token(iv, timestamp, data)), []byte(strings.ToLower(token))) == 1
}

// Decrypt reads the callback's base64 AES-128-CBC "data" field. Key is the API key, iv the operator.
func Decrypt(dataB64, key, iv string) ([]byte, error) {
	raw, err := base64.StdEncoding.DecodeString(dataB64)
	if err != nil {
		return nil, fmt.Errorf("atg: base64: %w", err)
	}
	return crypto.AESCBCDecrypt(raw, []byte(normalize(key)), []byte(normalize(iv)))
}
