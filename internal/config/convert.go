package config

import (
	"fmt"
	"net"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/isnogudus/obsdconf"
)

// This file is the bridge from the weft.toml of 0.9 and earlier to weft.conf,
// behind `weft -convert`. It is the only place that still knows TOML; a
// normal start reads weft.conf alone. It is a migration aid and can go once
// nobody has a weft.toml left.

// Converted is the result of ConvertTOML.
type Converted struct {
	// Conf is the weft.conf text, without the activation secret.
	Conf string
	// Secret is the activation secret of the TOML file, if it had one. It
	// belongs in a private file of its own (ActivationSecretConf).
	Secret string
	// Warnings name what the conversion could not carry over.
	Warnings []string
}

// ConvertTOML reads a weft.toml and returns the same settings as weft.conf.
// Only settings that differ from the defaults are written. With a non-empty
// secretsInclude the result starts with an include of that path, where the
// caller is expected to store Secret. Comments of the TOML file are lost.
//
// The result is read back and compared with what the TOML file said before
// it is returned, so a file that comes out of here means the same.
func ConvertTOML(path, secretsInclude string) (Converted, error) {
	var out Converted
	var raw map[string]any
	if _, err := toml.DecodeFile(path, &raw); err != nil {
		return out, fmt.Errorf("convert: reading %s: %w", path, err)
	}
	cfg := Default()
	keys := make([]string, 0, len(raw))
	for k := range raw {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		known, err := applyTOMLKey(&cfg, k, raw[k])
		if err != nil {
			return out, fmt.Errorf("convert: %s: %s: %w", path, k, err)
		}
		if !known {
			out.Warnings = append(out.Warnings, fmt.Sprintf("%s: unknown key %q left out", path, k))
		}
	}

	out.Secret = cfg.ActivationSecret
	cfg.ActivationSecret = ""
	body, err := renderConf(cfg)
	if err != nil {
		return out, fmt.Errorf("convert: %s: %w", path, err)
	}

	// Read the result back: it must parse, and it must say the same.
	back := Default()
	if err := parseConf(obsdconf.New("converted weft.conf", []byte(body), obsdconf.Options{Keywords: confKeywords}), &back); err != nil {
		return out, fmt.Errorf("convert: %s: the converted file does not parse, please report this: %w", path, err)
	}
	again, err := renderConf(back)
	if err != nil || again != body {
		return out, fmt.Errorf("convert: %s: the converted file does not mean the same as the original, please report this", path)
	}

	var head strings.Builder
	fmt.Fprintf(&head, "# weft.conf, converted from %s by weft -convert.\n", path)
	head.WriteString("# Settings left at their default are not listed; see weft.conf.example.\n")
	switch {
	case out.Secret != "" && secretsInclude != "":
		fmt.Fprintf(&head, "\n# The activation secret. This file and the included one must be private.\ninclude %s\n", quoteConf(secretsInclude))
	case out.Secret != "":
		out.Warnings = append(out.Warnings, fmt.Sprintf(
			"%s: activation_secret is not written to weft.conf; run again with -convert-secrets FILE to store it in a file of its own", path))
	}
	out.Conf = head.String() + body
	return out, nil
}

// applyTOMLKey sets the Config field for one top-level key of a weft.toml.
// It reports whether the key is one weft knew.
func applyTOMLKey(c *Config, key string, v any) (bool, error) {
	str := func(dst *string) error {
		s, ok := v.(string)
		if !ok {
			return fmt.Errorf("expected a string, got %T", v)
		}
		*dst = s
		return nil
	}
	boolean := func(dst *bool) error {
		b, ok := v.(bool)
		if !ok {
			return fmt.Errorf("expected true or false, got %T", v)
		}
		*dst = b
		return nil
	}
	integer := func(dst *int) error {
		n, ok := v.(int64)
		if !ok {
			return fmt.Errorf("expected a number, got %T", v)
		}
		*dst = int(n)
		return nil
	}
	list := func(dst *[]string) error {
		items, ok := v.([]any)
		if !ok {
			return fmt.Errorf("expected a list of strings, got %T", v)
		}
		*dst = nil
		for _, it := range items {
			s, ok := it.(string)
			if !ok {
				return fmt.Errorf("expected a list of strings, got an item of %T", it)
			}
			*dst = append(*dst, s)
		}
		return nil
	}
	duration := func(dst *Duration) error {
		var s string
		if err := str(&s); err != nil {
			return err
		}
		d, err := time.ParseDuration(s)
		if err != nil {
			return err
		}
		*dst = Duration(d)
		return nil
	}

	var err error
	switch key {
	case "ldap_url":
		err = str(&c.LDAPURL)
	case "base_dn":
		err = str(&c.BaseDN)
	case "directory":
		err = str(&c.Directory)
	case "user_id_attr":
		err = str(&c.UserIDAttr)
	case "tls_mode":
		var s string
		err = str(&s)
		c.TLSMode = TLSMode(s)
	case "ca_cert_file":
		err = str(&c.CACertFile)
	case "insecure_skip_verify":
		err = boolean(&c.InsecureSkipVerify)
	case "allow_plain_bind":
		err = boolean(&c.AllowPlainBind)
	case "admin_uid":
		err = str(&c.AdminUID)
	case "admin_dn":
		err = str(&c.AdminDN)
	case "allow_admin":
		err = boolean(&c.AllowAdmin)
	case "admin_can_change_own_password":
		err = boolean(&c.AdminCanChangeOwnPassword)
	case "people_ou":
		err = str(&c.PeopleOU)
	case "groups_ou":
		err = str(&c.GroupsOU)
	case "primary_group":
		err = str(&c.PrimaryGroup)
	case "uid_min":
		err = integer(&c.UIDMin)
	case "uid_max":
		err = integer(&c.UIDMax)
	case "gid_min":
		err = integer(&c.GIDMin)
	case "gid_max":
		err = integer(&c.GIDMax)
	case "home_template":
		err = str(&c.HomeTemplate)
	case "default_shell":
		err = str(&c.DefaultShell)
	case "mail_attr":
		err = str(&c.MailAttr)
	case "mail_alias_attr":
		err = str(&c.MailAliasAttr)
	case "user_attr":
		c.UserAttrs, err = tomlUserAttrs(v)
	case "user_extra_classes":
		err = list(&c.UserExtraClasses)
	case "enable_test_user_generator":
		err = boolean(&c.TestUserGenerator)
	case "test_user_mail_domain":
		err = str(&c.TestUserMailDomain)
	case "bcrypt_cost":
		err = integer(&c.BcryptCost)
	case "max_password_length":
		err = integer(&c.MaxPasswordLength)
	case "sandbox":
		err = boolean(&c.Sandbox)
	case "chroot":
		err = str(&c.Chroot)
	case "user":
		err = str(&c.User)
	case "group":
		err = str(&c.Group)
	case "log":
		err = str(&c.Log)
	case "syslog_tag":
		err = str(&c.SyslogTag)
	case "log_level":
		err = str(&c.LogLevel)
	case "listen_addr":
		err = str(&c.ListenAddr)
	case "tls_cert_file":
		err = str(&c.TLSCertFile)
	case "tls_key_file":
		err = str(&c.TLSKeyFile)
	case "session_timeout":
		err = duration(&c.SessionTimeout)
	case "cookie_secure":
		err = boolean(&c.CookieSecure)
	case "trusted_proxies":
		err = list(&c.TrustedProxies)
	case "activation_secret":
		err = str(&c.ActivationSecret)
	case "activation_link_ttl":
		err = duration(&c.ActivationLinkTTL)
	case "activation_marker_attr":
		err = str(&c.ActivationMarkerAttr)
	default:
		return false, nil
	}
	return true, err
}

// tomlUserAttrs reads the [[user_attr]] tables with their options.
func tomlUserAttrs(v any) ([]UserAttr, error) {
	tables, ok := v.([]map[string]any)
	if !ok {
		return nil, fmt.Errorf("expected [[user_attr]] tables, got %T", v)
	}
	text := func(t map[string]any, key string) (string, error) {
		x, ok := t[key]
		if !ok {
			return "", nil
		}
		s, ok := x.(string)
		if !ok {
			return "", fmt.Errorf("%s: expected a string, got %T", key, x)
		}
		return s, nil
	}
	var attrs []UserAttr
	for _, t := range tables {
		var a UserAttr
		var err error
		for key, dst := range map[string]*string{
			"attr": &a.Attr, "label_de": &a.LabelDE, "label_en": &a.LabelEN, "default": &a.Default,
		} {
			if *dst, err = text(t, key); err != nil {
				return nil, err
			}
		}
		if x, ok := t["required"]; ok {
			if a.Required, ok = x.(bool); !ok {
				return nil, fmt.Errorf("required: expected true or false, got %T", x)
			}
		}
		if x, ok := t["options"]; ok {
			opts, ok := x.([]map[string]any)
			if !ok {
				return nil, fmt.Errorf("options: expected [[user_attr.options]] tables, got %T", x)
			}
			for _, ot := range opts {
				var o UserAttrOption
				for key, dst := range map[string]*string{
					"value": &o.Value, "label_de": &o.LabelDE, "label_en": &o.LabelEN,
				} {
					if *dst, err = text(ot, key); err != nil {
						return nil, err
					}
				}
				a.Options = append(a.Options, o)
			}
		}
		attrs = append(attrs, a)
	}
	return attrs, nil
}

// confWord matches text that can stand in weft.conf without quotes.
var confWord = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9-]*$`)

// quoteConf returns s as a quoted string of weft.conf.
func quoteConf(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

// wordConf returns s bare where that reads the same, quoted otherwise.
func wordConf(s string) string {
	if confWord.MatchString(s) && !slices.Contains(confKeywords, s) {
		return s
	}
	return quoteConf(s)
}

// durationConf writes d in the units weft.conf takes, largest first.
func durationConf(d time.Duration) (string, error) {
	if d <= 0 || d%time.Millisecond != 0 {
		return "", fmt.Errorf("duration %s cannot be written in weft.conf", d)
	}
	var b strings.Builder
	for _, u := range []struct {
		unit time.Duration
		name string
	}{{24 * time.Hour, "d"}, {time.Hour, "h"}, {time.Minute, "m"}, {time.Second, "s"}, {time.Millisecond, "ms"}} {
		if n := d / u.unit; n > 0 {
			fmt.Fprintf(&b, "%d%s", n, u.name)
			d -= n * u.unit
		}
	}
	return b.String(), nil
}

// labelsConf writes the label part of an attribute or option, with a leading
// space, or nothing if there is no label.
func labelsConf(de, en string) string {
	s := ""
	if de != "" {
		s += " de " + quoteConf(de)
	}
	if en != "" {
		s += " en " + quoteConf(en)
	}
	if s == "" {
		return ""
	}
	return " label" + s
}

// renderConf writes the settings of c that differ from the defaults as
// weft.conf. The activation secret is never written.
func renderConf(c Config) (string, error) {
	d := Default()
	var b strings.Builder
	section := func(lines []string) {
		if len(lines) > 0 {
			b.WriteString("\n" + strings.Join(lines, "\n") + "\n")
		}
	}
	block := func(head string, inner []string) []string {
		if len(inner) == 0 {
			return nil
		}
		lines := []string{head + " {"}
		for _, l := range inner {
			lines = append(lines, "\t"+l)
		}
		return append(lines, "}")
	}
	onOff := func(on bool, words string) string {
		if on {
			return words
		}
		return "no " + words
	}

	// directory
	var dir []string
	add := func(cond bool, line string) {
		if cond {
			dir = append(dir, line)
		}
	}
	add(c.BaseDN != d.BaseDN, "base "+quoteConf(c.BaseDN))
	add(c.Directory != d.Directory, "type "+wordConf(c.Directory))
	add(c.UserIDAttr != d.UserIDAttr, "naming attribute "+wordConf(c.UserIDAttr))
	add(c.TLSMode != d.TLSMode, "tls "+wordConf(string(c.TLSMode)))
	add(c.CACertFile != d.CACertFile, "ca file "+quoteConf(c.CACertFile))
	add(c.InsecureSkipVerify != d.InsecureSkipVerify, onOff(!c.InsecureSkipVerify, "tls verify"))
	add(c.AllowPlainBind != d.AllowPlainBind, onOff(c.AllowPlainBind, "plain bind"))
	add(c.AdminUID != d.AdminUID, "admin uid "+quoteConf(c.AdminUID))
	add(c.AdminDN != d.AdminDN, "admin dn "+quoteConf(c.AdminDN))
	add(c.AllowAdmin != d.AllowAdmin, onOff(c.AllowAdmin, "admin login"))
	add(c.AdminCanChangeOwnPassword != d.AdminCanChangeOwnPassword, onOff(c.AdminCanChangeOwnPassword, "admin password change"))
	add(c.PeopleOU != d.PeopleOU, "people ou "+quoteConf(c.PeopleOU))
	add(c.GroupsOU != d.GroupsOU, "groups ou "+quoteConf(c.GroupsOU))
	add(c.PrimaryGroup != d.PrimaryGroup, "primary group "+quoteConf(c.PrimaryGroup))
	add(c.UIDMin != d.UIDMin || c.UIDMax != d.UIDMax, fmt.Sprintf("uid range %d %d", c.UIDMin, c.UIDMax))
	add(c.GIDMin != d.GIDMin || c.GIDMax != d.GIDMax, fmt.Sprintf("gid range %d %d", c.GIDMin, c.GIDMax))
	add(c.HomeTemplate != d.HomeTemplate, "home "+quoteConf(c.HomeTemplate))
	add(c.DefaultShell != d.DefaultShell, "shell "+quoteConf(c.DefaultShell))
	add(c.MailAttr != d.MailAttr, "mail attribute "+quoteConf(c.MailAttr))
	add(c.MailAliasAttr != d.MailAliasAttr, "mail alias attribute "+quoteConf(c.MailAliasAttr))
	if len(c.UserExtraClasses) > 0 {
		words := make([]string, len(c.UserExtraClasses))
		for i, oc := range c.UserExtraClasses {
			words[i] = wordConf(oc)
		}
		dir = append(dir, "extra classes { "+strings.Join(words, " ")+" }")
	}
	switch {
	case c.LDAPURL != "" && len(dir) == 0:
		section([]string{"directory " + quoteConf(c.LDAPURL)})
	case c.LDAPURL != "":
		section(block("directory "+quoteConf(c.LDAPURL), dir))
	default:
		section(block("directory", dir))
	}

	// attributes
	var attrs []string
	for _, a := range c.UserAttrs {
		if a.Attr == "" {
			return "", fmt.Errorf("a [[user_attr]] table has no attr")
		}
		var settings []string
		if l := labelsConf(a.LabelDE, a.LabelEN); l != "" {
			settings = append(settings, strings.TrimPrefix(l, " "))
		}
		if a.Required {
			settings = append(settings, "required")
		}
		if a.Default != "" {
			settings = append(settings, "default "+wordConf(a.Default))
		}
		if len(a.Options) == 0 {
			attrs = append(attrs, strings.Join(append([]string{"attribute " + wordConf(a.Attr)}, settings...), " "))
			continue
		}
		for _, o := range a.Options {
			value := `""`
			if o.Value != "" {
				value = wordConf(o.Value)
			}
			settings = append(settings, "option "+value+labelsConf(o.LabelDE, o.LabelEN))
		}
		if len(attrs) > 0 {
			attrs = append(attrs, "")
		}
		attrs = append(attrs, block("attribute "+wordConf(a.Attr), settings)...)
	}
	section(attrs)

	// test users
	switch {
	case c.TestUserGenerator && c.TestUserMailDomain != "":
		section(block("test users", []string{"mail domain " + quoteConf(c.TestUserMailDomain)}))
	case c.TestUserGenerator:
		section([]string{"test users"})
	}

	// password
	var pw []string
	if c.BcryptCost != d.BcryptCost {
		pw = append(pw, fmt.Sprintf("bcrypt cost %d", c.BcryptCost))
	}
	if c.MaxPasswordLength != d.MaxPasswordLength {
		pw = append(pw, fmt.Sprintf("max length %d", c.MaxPasswordLength))
	}
	section(block("password", pw))

	// activation (without the secret)
	var act []string
	if c.ActivationLinkTTL != d.ActivationLinkTTL {
		s, err := durationConf(c.ActivationLinkTTL.D())
		if err != nil {
			return "", fmt.Errorf("activation_link_ttl: %w", err)
		}
		act = append(act, "link ttl "+s)
	}
	if c.ActivationMarkerAttr != d.ActivationMarkerAttr {
		act = append(act, "marker attribute "+wordConf(c.ActivationMarkerAttr))
	}
	section(block("activation", act))

	// sandbox
	var sb []string
	if c.Sandbox != d.Sandbox {
		sb = append(sb, onOff(c.Sandbox, "sandbox"))
	}
	if c.Chroot != d.Chroot {
		if c.Chroot == "" {
			sb = append(sb, "no chroot")
		} else {
			sb = append(sb, "chroot "+quoteConf(c.Chroot))
		}
	}
	if c.User != d.User {
		if c.User == "" {
			sb = append(sb, "no user")
		} else {
			sb = append(sb, "user "+quoteConf(c.User))
		}
	}
	if c.Group != d.Group {
		sb = append(sb, "group "+quoteConf(c.Group))
	}
	section(sb)

	// logging
	var lg []string
	if c.Log != d.Log || c.SyslogTag != d.SyslogTag {
		line := "log to " + wordConf(c.Log)
		if c.SyslogTag != d.SyslogTag {
			line += " tag " + quoteConf(c.SyslogTag)
		}
		lg = append(lg, line)
	}
	if c.LogLevel != d.LogLevel {
		lg = append(lg, "log level "+wordConf(c.LogLevel))
	}
	section(lg)

	// HTTP server
	var http []string
	if c.ListenAddr != d.ListenAddr {
		host, port, err := net.SplitHostPort(c.ListenAddr)
		if err != nil {
			return "", fmt.Errorf("listen_addr %q: %w", c.ListenAddr, err)
		}
		if host == "" {
			host = "*"
		} else if !confWord.MatchString(host) && net.ParseIP(host) == nil {
			host = quoteConf(host)
		}
		http = append(http, "listen on "+host+" port "+port)
	}
	if c.TLSCertFile != d.TLSCertFile {
		http = append(http, "tls certificate "+quoteConf(c.TLSCertFile))
	}
	if c.TLSKeyFile != d.TLSKeyFile {
		http = append(http, "tls key "+quoteConf(c.TLSKeyFile))
	}
	if c.SessionTimeout != d.SessionTimeout {
		s, err := durationConf(c.SessionTimeout.D())
		if err != nil {
			return "", fmt.Errorf("session_timeout: %w", err)
		}
		http = append(http, "session timeout "+s)
	}
	if c.CookieSecure != d.CookieSecure {
		http = append(http, onOff(c.CookieSecure, "cookie secure"))
	}
	if len(c.TrustedProxies) > 0 {
		http = append(http, "trusted proxies { "+strings.Join(c.TrustedProxies, " ")+" }")
	}
	section(http)

	return b.String(), nil
}
