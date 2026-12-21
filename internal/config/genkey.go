package config

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
)

// NewActivationSecret returns a fresh activation secret: 32 random bytes in
// base64, the same as `openssl rand -base64 32`.
func NewActivationSecret() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generating activation secret: %w", err)
	}
	return base64.StdEncoding.EncodeToString(b), nil
}

// ActivationSecretConf returns secret as a file for weft.conf to include.
func ActivationSecretConf(secret string) string {
	return "# Activation secret for weft. Keep this file private (chmod 0640 or 0600)\n" +
		"# and read it from weft.conf with:  include \"/etc/weft.secrets\"\n" +
		"activation {\n\tsecret \"" + secret + "\"\n}\n"
}
