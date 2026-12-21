package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// writeConf writes a configuration file with the given mode into a fresh
// directory and returns its path.
func writeConf(t *testing.T, name, body string, mode os.FileMode) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(body), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
	return path
}

const fullConf = `
ca = "/etc/ssl/ldap-ca.pem"

listen on * port 9000
tls certificate "/etc/ssl/weft.crt"
tls key "/etc/ssl/private/weft.key"
session timeout 15m
no cookie secure
trusted proxies { 127.0.0.1, 10.0.0.0/8 }

log to syslog tag "weft-test"
log level debug

no sandbox
no chroot
user "www"
group "www"

directory "ldap://ldap.example.org" {
	type openldap
	base "dc=example,dc=org"
	naming attribute cn
	tls starttls
	ca file $ca
	no tls verify
	plain bind
	admin uid "root"
	admin dn "cn=admin,dc=example,dc=org"
	no admin login
	no admin password change
	people ou "users"
	groups ou "teams"
	primary group "staff"
	uid range 2000 2999
	gid range 3000 3999
	home "/users/{uid}"
	shell "/bin/sh"
	mail attribute "mailAddress"
	mail alias attribute "mailAlias"
	extra classes { policePerson radioUser }
}

password {
	bcrypt cost 10
	max length 64
}

activation {
	link ttl 3d
	marker attribute businessCategory
}

attribute title label de "Dienstfunktion" en "Title" required
attribute st label en "State"

attribute destinationIndicator {
	label de "Externe Sichtbarkeit" en "External visibility"
	default ShowEverywhere
	option ShowEverywhere label de "Überall sichtbar" en "Visible everywhere"
	option HideExternally label de "Nur lokal"
	option "" label en "Not set"
}

test users {
	mail domain "test.example.org"
}
`

func TestConfFull(t *testing.T) {
	c, warnings, err := LoadWithWarnings(writeConf(t, "weft.conf", fullConf, 0o644))
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", warnings)
	}
	str := map[string][2]string{
		"listen":       {c.ListenAddr, ":9000"},
		"tls cert":     {c.TLSCertFile, "/etc/ssl/weft.crt"},
		"tls key":      {c.TLSKeyFile, "/etc/ssl/private/weft.key"},
		"log":          {c.Log, "syslog"},
		"syslog tag":   {c.SyslogTag, "weft-test"},
		"log level":    {c.LogLevel, "debug"},
		"chroot":       {c.Chroot, ""},
		"user":         {c.User, "www"},
		"group":        {c.Group, "www"},
		"url":          {c.LDAPURL, "ldap://ldap.example.org"},
		"type":         {c.Directory, DirectoryOpenLDAP},
		"base":         {c.BaseDN, "dc=example,dc=org"},
		"naming":       {c.UserIDAttr, "cn"},
		"tls mode":     {string(c.TLSMode), string(TLSStartTLS)},
		"ca file":      {c.CACertFile, "/etc/ssl/ldap-ca.pem"},
		"admin uid":    {c.AdminUID, "root"},
		"admin dn":     {c.AdminDN, "cn=admin,dc=example,dc=org"},
		"people ou":    {c.PeopleOU, "users"},
		"groups ou":    {c.GroupsOU, "teams"},
		"primary":      {c.PrimaryGroup, "staff"},
		"home":         {c.HomeTemplate, "/users/{uid}"},
		"shell":        {c.DefaultShell, "/bin/sh"},
		"mail":         {c.MailAttr, "mailAddress"},
		"mail alias":   {c.MailAliasAttr, "mailAlias"},
		"marker":       {c.ActivationMarkerAttr, "businessCategory"},
		"test domain":  {c.TestUserMailDomain, "test.example.org"},
		"proxies":      {strings.Join(c.TrustedProxies, " "), "127.0.0.1 10.0.0.0/8"},
		"extra class":  {strings.Join(c.UserExtraClasses, " "), "policePerson radioUser"},
		"activation s": {c.ActivationSecret, ""},
	}
	for name, v := range str {
		if v[0] != v[1] {
			t.Errorf("%s = %q, want %q", name, v[0], v[1])
		}
	}
	if c.CookieSecure || c.Sandbox || c.AllowAdmin || c.AdminCanChangeOwnPassword {
		t.Errorf("negated switches not applied: cookie=%v sandbox=%v admin=%v pwchange=%v",
			c.CookieSecure, c.Sandbox, c.AllowAdmin, c.AdminCanChangeOwnPassword)
	}
	if !c.InsecureSkipVerify || !c.AllowPlainBind || !c.TestUserGenerator {
		t.Errorf("switches not applied: skipverify=%v plain=%v testusers=%v",
			c.InsecureSkipVerify, c.AllowPlainBind, c.TestUserGenerator)
	}
	if c.SessionTimeout.D() != 15*time.Minute || c.ActivationLinkTTL.D() != 72*time.Hour {
		t.Errorf("durations: session=%v ttl=%v", c.SessionTimeout.D(), c.ActivationLinkTTL.D())
	}
	if c.UIDMin != 2000 || c.UIDMax != 2999 || c.GIDMin != 3000 || c.GIDMax != 3999 {
		t.Errorf("id ranges: %d-%d %d-%d", c.UIDMin, c.UIDMax, c.GIDMin, c.GIDMax)
	}
	if c.BcryptCost != 10 || c.MaxPasswordLength != 64 {
		t.Errorf("password: cost=%d max=%d", c.BcryptCost, c.MaxPasswordLength)
	}

	if len(c.UserAttrs) != 3 {
		t.Fatalf("attributes: %+v", c.UserAttrs)
	}
	title, st, di := c.UserAttrs[0], c.UserAttrs[1], c.UserAttrs[2]
	if title.Attr != "title" || title.LabelDE != "Dienstfunktion" || title.LabelEN != "Title" || !title.Required {
		t.Errorf("one-line attribute: %+v", title)
	}
	if st.Attr != "st" || st.LabelDE != "" || st.LabelEN != "State" || st.Required {
		t.Errorf("attribute with one label: %+v", st)
	}
	if di.Default != "ShowEverywhere" || di.LabelDE != "Externe Sichtbarkeit" || len(di.Options) != 3 {
		t.Fatalf("attribute block: %+v", di)
	}
	if o := di.Options[0]; o.Value != "ShowEverywhere" || o.LabelDE != "Überall sichtbar" || o.LabelEN != "Visible everywhere" {
		t.Errorf("option: %+v", o)
	}
	if o := di.Options[2]; o.Value != "" || o.LabelEN != "Not set" {
		t.Errorf("empty option: %+v", o)
	}
}

func TestConfDefaultsAndMinimal(t *testing.T) {
	c, err := Load(writeConf(t, "weft.conf", `
directory "ldaps://ldap.example.org:636" {
	base "dc=example,dc=org"
}
listen on 127.0.0.1
test users
`, 0o644))
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Validate(); err != nil {
		t.Fatalf("minimal configuration should validate: %v", err)
	}
	if c.ListenAddr != "127.0.0.1:8080" {
		t.Errorf("default port: %q", c.ListenAddr)
	}
	if !c.TestUserGenerator || c.TestUserMailDomain != "" {
		t.Errorf("test users without block: %v %q", c.TestUserGenerator, c.TestUserMailDomain)
	}
	want := Default()
	if c.AdminUID != want.AdminUID || c.Chroot != want.Chroot || !c.CookieSecure || c.UIDMin != want.UIDMin {
		t.Errorf("defaults lost: %+v", c)
	}

	// A file may leave the URL to the environment and still set options.
	c, err = Load(writeConf(t, "weft.conf", "directory {\n\tadmin dn \"cn=admin,dc=example,dc=org\"\n}\n", 0o644))
	if err != nil {
		t.Fatal(err)
	}
	if c.LDAPURL != "" || c.AdminDN != "cn=admin,dc=example,dc=org" {
		t.Errorf("directory block without URL: %q %q", c.LDAPURL, c.AdminDN)
	}
}

func TestConfReportsAllErrors(t *testing.T) {
	_, err := Load(writeConf(t, "weft.conf", `
listen on 127.0.0.1 port 99999
frobnicate yes
directory "ldaps://x" {
	tls sometimes
	uid range 10
}
attribute title label fr "Titre"
session timeout soon
`, 0o644))
	if err == nil {
		t.Fatal("expected errors")
	}
	msg := err.Error()
	for _, line := range []string{":2:", ":3:", ":5:", ":6:", ":8:", ":9:"} {
		if !strings.Contains(msg, "weft.conf"+line) {
			t.Errorf("no error reported for line %s in:\n%s", strings.Trim(line, ":"), msg)
		}
	}
	if !strings.Contains(msg, `unknown statement "frobnicate"`) {
		t.Errorf("unknown statement not named:\n%s", msg)
	}
}

func TestConfUnusedMacroWarning(t *testing.T) {
	_, warnings, err := LoadWithWarnings(writeConf(t, "weft.conf", "ldap_ca = \"/etc/ssl/ca.pem\"\nlog level warn\n", 0o644))
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "ldap_ca") {
		t.Fatalf("warnings = %v", warnings)
	}
}

func TestConfRejectsTOML(t *testing.T) {
	_, err := Load(writeConf(t, "weft.toml", "ldap_url = \"ldaps://x\"\n", 0o600))
	if err == nil || !strings.Contains(err.Error(), "no longer reads TOML") {
		t.Fatalf("a .toml file should be refused with a pointer to the migration, got %v", err)
	}
}

func TestConfSecretNeedsPrivateFiles(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file modes are not checked on this platform")
	}
	const secret = "q8fJ2+Zk/abcDEF0123456789abcdefghijklmnopq="
	body := "activation {\n\tsecret \"" + secret + "\"\n}\n"

	// The secret in a private file is accepted, base64 padding included.
	c, err := Load(writeConf(t, "weft.conf", body, 0o600))
	if err != nil {
		t.Fatal(err)
	}
	if c.ActivationSecret != secret {
		t.Fatalf("secret = %q", c.ActivationSecret)
	}
	if _, err := Load(writeConf(t, "weft.conf", body, 0o640)); err != nil {
		t.Fatalf("group readable should be accepted: %v", err)
	}

	// The same file readable by others is refused.
	_, err = Load(writeConf(t, "weft.conf", body, 0o644))
	if err == nil || !strings.Contains(err.Error(), "must be private") {
		t.Fatalf("world readable file with a secret should be refused, got %v", err)
	}

	// A private secrets file does not help if the file including it is open.
	dir := t.TempDir()
	secrets := filepath.Join(dir, "weft.secrets")
	main := filepath.Join(dir, "weft.conf")
	if err := os.WriteFile(secrets, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(main, []byte("include \"weft.secrets\"\nlog level warn\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(main); err == nil {
		t.Fatal("open main file including a secret should be refused")
	}
	if err := os.Chmod(main, 0o640); err != nil {
		t.Fatal(err)
	}
	c, err = Load(main)
	if err != nil {
		t.Fatalf("private main file with private include: %v", err)
	}
	if c.ActivationSecret != secret || c.LogLevel != "warn" {
		t.Fatalf("include not applied: %q %q", c.ActivationSecret, c.LogLevel)
	}

	// Without a secret the mode does not matter.
	if _, err := Load(writeConf(t, "weft.conf", "log level warn\n", 0o644)); err != nil {
		t.Fatalf("open file without a secret: %v", err)
	}
}

func TestActivationSecretFile(t *testing.T) {
	const secret = "q8fJ2+Zk/abcDEF0123456789abcdefghijklmnopq="
	// A raw file as Docker and Kubernetes write it: the value, a newline,
	// readable by everyone inside the container.
	raw := writeConf(t, "weft_activation", secret+"\n", 0o444)

	t.Setenv("WEFT_ACTIVATION_SECRET_FILE", raw)
	c, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	if c.ActivationSecret != secret {
		t.Fatalf("secret = %q", c.ActivationSecret)
	}

	// It overrides a secret from weft.conf, like every environment variable.
	conf := writeConf(t, "weft.conf", "activation {\n\tsecret \"0123456789abcdef0123456789abcdef-from-file\"\n}\n", 0o600)
	if c, err = Load(conf); err != nil || c.ActivationSecret != secret {
		t.Fatalf("file variable should win over weft.conf: %q, %v", c.ActivationSecret, err)
	}

	// Value and file together are ambiguous.
	t.Setenv("WEFT_ACTIVATION_SECRET", "0123456789abcdef0123456789abcdef-from-env")
	if _, err := Load(""); err == nil || !strings.Contains(err.Error(), "both set") {
		t.Fatalf("value and file together should be refused, got %v", err)
	}
	t.Setenv("WEFT_ACTIVATION_SECRET", "")

	// A missing or empty file is an error, not a silently disabled feature.
	t.Setenv("WEFT_ACTIVATION_SECRET_FILE", filepath.Join(t.TempDir(), "missing"))
	if _, err := Load(""); err == nil {
		t.Fatal("missing secret file should be an error")
	}
	t.Setenv("WEFT_ACTIVATION_SECRET_FILE", writeConf(t, "empty", "\n", 0o444))
	if _, err := Load(""); err == nil || !strings.Contains(err.Error(), "is empty") {
		t.Fatalf("empty secret file should be an error, got %v", err)
	}
}

// What -genkey prints must be a file weft accepts as it is.
func TestGeneratedSecretLoads(t *testing.T) {
	a, err := NewActivationSecret()
	if err != nil {
		t.Fatal(err)
	}
	b, err := NewActivationSecret()
	if err != nil {
		t.Fatal(err)
	}
	if a == b || len(a) < MinActivationSecretLength {
		t.Fatalf("secrets should be fresh and long enough: %q %q", a, b)
	}

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "weft.secrets"), []byte(ActivationSecretConf(a)), 0o600); err != nil {
		t.Fatal(err)
	}
	main := filepath.Join(dir, "weft.conf")
	body := "include \"weft.secrets\"\ndirectory \"ldaps://ldap.example.org:636\" {\n\tbase \"dc=example,dc=org\"\n}\n"
	if err := os.WriteFile(main, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(main)
	if err != nil {
		t.Fatal(err)
	}
	if c.ActivationSecret != a {
		t.Fatalf("secret = %q, want %q", c.ActivationSecret, a)
	}
	if err := c.Validate(); err != nil {
		t.Fatalf("configuration with a generated secret should validate: %v", err)
	}
}

// The shipped examples must stay loadable, and what they leave active must
// validate.
func TestConfExamples(t *testing.T) {
	for _, path := range []string{"../../weft.conf.example", "../../contrib/docker/weft.conf"} {
		c, warnings, err := LoadWithWarnings(path)
		if err != nil {
			t.Errorf("%s: %v", path, err)
			continue
		}
		if len(warnings) != 0 {
			t.Errorf("%s: %v", path, warnings)
		}
		if strings.HasSuffix(path, ".example") {
			if err := c.Validate(); err != nil {
				t.Errorf("%s: %v", path, err)
			}
		}
	}
}

// Every commented-out statement of the example must be valid once the
// comment sign is removed; this keeps the documentation from drifting.
func TestConfExampleUncommented(t *testing.T) {
	raw, err := os.ReadFile("../../weft.conf.example")
	if err != nil {
		t.Fatal(err)
	}
	// Lines that start a statement when uncommented: "# word ..." where the
	// first word is a keyword of the grammar, at any block depth.
	var out []string
	for _, line := range strings.Split(string(raw), "\n") {
		trimmed := strings.TrimLeft(line, "\t")
		indent := line[:len(line)-len(trimmed)]
		rest, commented := strings.CutPrefix(trimmed, "# ")
		if !commented {
			rest, commented = strings.CutPrefix(trimmed, "#\t")
		}
		if commented && exampleStatement(rest) {
			out = append(out, indent+rest)
			continue
		}
		out = append(out, line)
	}
	body := strings.Join(out, "\n")
	// The example names two alternatives for a few settings; keep the last.
	path := writeConf(t, "weft.conf", body, 0o600)
	if _, _, err := LoadWithWarnings(path); err != nil {
		t.Fatalf("uncommented example does not parse:\n%v", err)
	}
}

// exampleStatement reports whether a commented line of the example is a
// statement rather than prose.
func exampleStatement(s string) bool {
	s = strings.TrimLeft(s, "\t ")
	if s == "}" {
		return true
	}
	for _, prefix := range []string{
		"type ldapd", "naming attribute uid", "ca file \"", "no tls verify ", "plain bind ",
		"admin dn \"cn=", "no admin login", "no admin password change", "people ou \"", "groups ou \"",
		"primary group \"", "uid range ", "gid range ", "home \"", "shell \"", "mail attribute \"",
		"mail alias attribute \"", "extra classes {", "attribute ", "label de ", "default ShowEverywhere",
		"option ", "test users", "mail domain \"", "password {", "bcrypt cost ", "max length ",
		"activation {", "link ttl ", "marker attribute businessCategory", "no sandbox", "chroot \"",
		"user \"", "group \"", "log to ", "log level info", "tls certificate \"", "tls key \"",
		"session timeout 30m", "trusted proxies { 127",
	} {
		if strings.HasPrefix(s, prefix) {
			return true
		}
	}
	return false
}
