// Package dg is the DG vendor. It has wallet callbacks only (no game launch here).
package dg

import (
	"crypto/subtle"
	"errors"
)

const Code = "DG"

// Config is t_vendor_config.settings for DG.
type Config struct {
	SecretKey string `json:"secret_key"`
}

func (c *Config) Validate() error {
	if c.SecretKey == "" {
		return errors.New("secret_key is required")
	}
	return nil
}

// KeyMatches compares the "secret-key" header to the configured secret in constant time.
func (c *Config) KeyMatches(got string) bool {
	return subtle.ConstantTimeCompare([]byte(got), []byte(c.SecretKey)) == 1
}
