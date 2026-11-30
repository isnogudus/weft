package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

// Load builds a Config from defaults, then the TOML file at path (if non-empty),
// then WEFT_* environment overrides. Flags are applied by the caller afterwards.
// It does not call Validate; the caller does, after applying flags.
func Load(path string) (Config, error) {
	cfg := Default()
	if path != "" {
		if _, err := toml.DecodeFile(path, &cfg); err != nil {
			return cfg, fmt.Errorf("config: reading %s: %w", path, err)
		}
	}
	if err := applyEnv(&cfg); err != nil {
		return cfg, err
	}
	return cfg, nil
}

// applyEnv overlays WEFT_* environment variables. Only the most operationally
// relevant keys are exposed as env (the rest live in the TOML file).
func applyEnv(c *Config) error {
	envStr("WEFT_LDAP_URL", &c.LDAPURL)
	envStr("WEFT_BASE_DN", &c.BaseDN)
	envStr("WEFT_DIRECTORY", &c.Directory)
	envStr("WEFT_USER_ID_ATTR", &c.UserIDAttr)
	if err := envBool("WEFT_TEST_USER_GENERATOR", &c.TestUserGenerator); err != nil {
		return err
	}
	envStr("WEFT_TEST_USER_MAIL_DOMAIN", &c.TestUserMailDomain)
	envStr("WEFT_ADMIN_UID", &c.AdminUID)
	envStr("WEFT_ADMIN_DN", &c.AdminDN)
	if err := envBool("WEFT_ALLOW_ADMIN", &c.AllowAdmin); err != nil {
		return err
	}
	if err := envBool("WEFT_ADMIN_CAN_CHANGE_OWN_PASSWORD", &c.AdminCanChangeOwnPassword); err != nil {
		return err
	}
	envStr("WEFT_CHROOT", &c.Chroot)
	envStr("WEFT_USER", &c.User)
	envStr("WEFT_GROUP", &c.Group)
	envStr("WEFT_LOG", &c.Log)
	envStr("WEFT_SYSLOG_TAG", &c.SyslogTag)
	envStr("WEFT_LOG_LEVEL", &c.LogLevel)
	if err := envBool("WEFT_SANDBOX", &c.Sandbox); err != nil {
		return err
	}
	envStr("WEFT_LISTEN_ADDR", &c.ListenAddr)
	envStr("WEFT_CA_CERT_FILE", &c.CACertFile)
	envStr("WEFT_TLS_CERT_FILE", &c.TLSCertFile)
	envStr("WEFT_TLS_KEY_FILE", &c.TLSKeyFile)
	if v := os.Getenv("WEFT_TLS_MODE"); v != "" {
		c.TLSMode = TLSMode(v)
	}
	if err := envBool("WEFT_INSECURE_SKIP_VERIFY", &c.InsecureSkipVerify); err != nil {
		return err
	}
	if err := envBool("WEFT_ALLOW_PLAIN_BIND", &c.AllowPlainBind); err != nil {
		return err
	}
	if err := envBool("WEFT_COOKIE_SECURE", &c.CookieSecure); err != nil {
		return err
	}
	if v := os.Getenv("WEFT_TRUSTED_PROXIES"); v != "" {
		c.TrustedProxies = nil
		for _, p := range strings.Split(v, ",") {
			if p = strings.TrimSpace(p); p != "" {
				c.TrustedProxies = append(c.TrustedProxies, p)
			}
		}
	}
	if err := envInt("WEFT_BCRYPT_COST", &c.BcryptCost); err != nil {
		return err
	}
	if err := envDuration("WEFT_SESSION_TIMEOUT", &c.SessionTimeout); err != nil {
		return err
	}
	envStr("WEFT_ACTIVATION_SECRET", &c.ActivationSecret)
	envStr("WEFT_ACTIVATION_MARKER_ATTR", &c.ActivationMarkerAttr)
	if err := envDuration("WEFT_ACTIVATION_LINK_TTL", &c.ActivationLinkTTL); err != nil {
		return err
	}
	return nil
}

func envDuration(key string, dst *Duration) error {
	v := os.Getenv(key)
	if v == "" {
		return nil
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return fmt.Errorf("config: %s: %w", key, err)
	}
	*dst = Duration(d)
	return nil
}

func envStr(key string, dst *string) {
	if v := os.Getenv(key); v != "" {
		*dst = v
	}
}

func envBool(key string, dst *bool) error {
	v := os.Getenv(key)
	if v == "" {
		return nil
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return fmt.Errorf("config: %s: %w", key, err)
	}
	*dst = b
	return nil
}

func envInt(key string, dst *int) error {
	v := os.Getenv(key)
	if v == "" {
		return nil
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return fmt.Errorf("config: %s: %w", key, err)
	}
	*dst = n
	return nil
}
