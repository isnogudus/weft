package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// everyKeyTOML sets every key weft.toml had to a value that differs from the
// default, so a field the converter forgets shows up.
const everyKeyTOML = `
ldap_url = "ldap://ldap.example.org"
base_dn = "dc=example,dc=org"
directory = "openldap"
user_id_attr = "cn"
tls_mode = "starttls"
ca_cert_file = "/etc/ssl/ldap-ca.pem"
insecure_skip_verify = true
allow_plain_bind = true
admin_uid = "root"
admin_dn = "cn=admin,dc=example,dc=org"
allow_admin = false
admin_can_change_own_password = false
people_ou = "users"
groups_ou = "teams"
primary_group = "staff"
uid_min = 2000
uid_max = 2999
gid_min = 3000
gid_max = 3999
home_template = "/users/{uid}"
default_shell = "/bin/sh"
mail_attr = "mailAddress"
mail_alias_attr = "mailAlias"
user_extra_classes = ["policePerson", "radioUser"]
enable_test_user_generator = true
test_user_mail_domain = "test.example.org"
bcrypt_cost = 10
max_password_length = 64
sandbox = false
chroot = ""
user = ""
group = "www"
log = "syslog"
syslog_tag = "weft-test"
log_level = "debug"
listen_addr = ":9000"
tls_cert_file = "/etc/ssl/weft.crt"
tls_key_file = "/etc/ssl/private/weft.key"
session_timeout = "1h30m"
cookie_secure = false
trusted_proxies = ["127.0.0.1", "10.0.0.0/8"]
activation_secret = "q8fJ2+Zk/abcDEF0123456789abcdefghijklmnopq="
activation_link_ttl = "72h"
activation_marker_attr = "businessCategory"

[[user_attr]]
attr = "title"
label_de = "Dienst \"funktion\""
label_en = "Title"
required = true

[[user_attr]]
attr = "st"

[[user_attr]]
attr = "destinationIndicator"
label_de = "Externe Sichtbarkeit"
default = "ShowEverywhere"

  [[user_attr.options]]
  value = "ShowEverywhere"
  label_de = "Überall sichtbar"
  label_en = "Visible everywhere"

  [[user_attr.options]]
  value = ""
  label_en = "Not set"

  [[user_attr.options]]
  value = "Hide Externally"
`

func TestConvertTOMLEveryKey(t *testing.T) {
	dir := t.TempDir()
	tomlPath := filepath.Join(dir, "weft.toml")
	if err := os.WriteFile(tomlPath, []byte(everyKeyTOML), 0o600); err != nil {
		t.Fatal(err)
	}
	secrets := filepath.Join(dir, "weft.secrets")
	res, err := ConvertTOML(tomlPath, secrets)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Warnings) != 0 {
		t.Fatalf("warnings: %v", res.Warnings)
	}
	const secret = "q8fJ2+Zk/abcDEF0123456789abcdefghijklmnopq="
	if res.Secret != secret {
		t.Fatalf("secret = %q", res.Secret)
	}
	if strings.Contains(res.Conf, secret) {
		t.Fatal("the activation secret must not be written to weft.conf")
	}

	// Store both files as -convert does and load them the normal way.
	if err := os.WriteFile(secrets, []byte(ActivationSecretConf(res.Secret)), 0o600); err != nil {
		t.Fatal(err)
	}
	confPath := filepath.Join(dir, "weft.conf")
	if err := os.WriteFile(confPath, []byte(res.Conf), 0o600); err != nil {
		t.Fatal(err)
	}
	got, warnings, err := LoadWithWarnings(confPath)
	if err != nil {
		t.Fatalf("converted file does not load: %v\n%s", err, res.Conf)
	}
	if len(warnings) != 0 {
		t.Fatalf("warnings: %v", warnings)
	}

	want := Config{
		LDAPURL: "ldap://ldap.example.org", BaseDN: "dc=example,dc=org",
		Directory: DirectoryOpenLDAP, UserIDAttr: "cn",
		TLSMode: TLSStartTLS, CACertFile: "/etc/ssl/ldap-ca.pem", InsecureSkipVerify: true, AllowPlainBind: true,
		AdminUID: "root", AdminDN: "cn=admin,dc=example,dc=org", AllowAdmin: false, AdminCanChangeOwnPassword: false,
		PeopleOU: "users", GroupsOU: "teams", PrimaryGroup: "staff",
		UIDMin: 2000, UIDMax: 2999, GIDMin: 3000, GIDMax: 3999,
		HomeTemplate: "/users/{uid}", DefaultShell: "/bin/sh",
		MailAttr: "mailAddress", MailAliasAttr: "mailAlias",
		UserAttrs: []UserAttr{
			{Attr: "title", LabelDE: `Dienst "funktion"`, LabelEN: "Title", Required: true},
			{Attr: "st"},
			{Attr: "destinationIndicator", LabelDE: "Externe Sichtbarkeit", Default: "ShowEverywhere", Options: []UserAttrOption{
				{Value: "ShowEverywhere", LabelDE: "Überall sichtbar", LabelEN: "Visible everywhere"},
				{Value: "", LabelEN: "Not set"},
				{Value: "Hide Externally"},
			}},
		},
		UserExtraClasses:  []string{"policePerson", "radioUser"},
		TestUserGenerator: true, TestUserMailDomain: "test.example.org",
		BcryptCost: 10, MaxPasswordLength: 64,
		Sandbox: false, Chroot: "", User: "", Group: "www",
		Log: "syslog", SyslogTag: "weft-test", LogLevel: "debug",
		ListenAddr: ":9000", TLSCertFile: "/etc/ssl/weft.crt", TLSKeyFile: "/etc/ssl/private/weft.key",
		SessionTimeout: Duration(90 * time.Minute), CookieSecure: false,
		TrustedProxies:   []string{"127.0.0.1", "10.0.0.0/8"},
		ActivationSecret: secret, ActivationLinkTTL: Duration(72 * time.Hour), ActivationMarkerAttr: "businessCategory",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("converted configuration differs.\n got: %+v\nwant: %+v\n\n%s", got, want, res.Conf)
	}

	// The test only means something if it covers every field: none of the
	// wanted values may be the zero value by accident of a new field.
	wv, dv := reflect.ValueOf(want), reflect.ValueOf(Default())
	for i := 0; i < wv.NumField(); i++ {
		if reflect.DeepEqual(wv.Field(i).Interface(), dv.Field(i).Interface()) {
			t.Errorf("field %s is at its default in this test; set it in everyKeyTOML", wv.Type().Field(i).Name)
		}
	}
}

func TestConvertTOMLMinimalAndDefaults(t *testing.T) {
	path := writeConf(t, "weft.toml", `
ldap_url = "ldaps://ldap.example.org:636"
base_dn  = "dc=example,dc=org"
tls_mode = "ldaps"
admin_uid = "admin"
listen_addr = "127.0.0.1:8080"
cookie_secure = true
session_timeout = "30m"
activation_link_ttl = "168h"
`, 0o600)
	res, err := ConvertTOML(path, "")
	if err != nil {
		t.Fatal(err)
	}
	// Everything but URL and base DN is a default and stays out.
	body := res.Conf[strings.Index(res.Conf, "\ndirectory"):]
	want := "\ndirectory \"ldaps://ldap.example.org:636\" {\n\tbase \"dc=example,dc=org\"\n}\n"
	if body != want {
		t.Fatalf("converted file:\n%s\nwant:\n%s", body, want)
	}
	if len(res.Warnings) != 0 || res.Secret != "" {
		t.Fatalf("warnings %v, secret %q", res.Warnings, res.Secret)
	}
}

func TestConvertTOMLWarnings(t *testing.T) {
	path := writeConf(t, "weft.toml", `
ldap_url = "ldaps://x:636"
base_dn = "dc=x"
frobnicate = 3
activation_secret = "0123456789abcdef0123456789abcdef0123"
`, 0o600)
	res, err := ConvertTOML(path, "")
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(res.Warnings, "\n")
	if !strings.Contains(joined, `unknown key "frobnicate"`) || !strings.Contains(joined, "-convert-secrets") {
		t.Fatalf("warnings: %v", res.Warnings)
	}
	if strings.Contains(res.Conf, "0123456789abcdef") || strings.Contains(res.Conf, "include") {
		t.Fatalf("secret or include leaked into the file:\n%s", res.Conf)
	}

	// A value of the wrong type is an error that names the key.
	bad := writeConf(t, "weft.toml", "uid_min = \"many\"\n", 0o600)
	if _, err := ConvertTOML(bad, ""); err == nil || !strings.Contains(err.Error(), "uid_min") {
		t.Fatalf("wrong type should be reported with its key, got %v", err)
	}
}
