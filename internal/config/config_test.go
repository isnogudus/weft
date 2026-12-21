package config

import (
	"strings"
	"testing"
	"time"
)

func validBase() Config {
	c := Default()
	c.LDAPURL = "ldaps://ldap.example.org:636"
	c.BaseDN = "dc=example,dc=org"
	return c
}

func TestValidate(t *testing.T) {
	if err := validBase().Validate(); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}

	c := validBase()
	c.LDAPURL = ""
	if err := c.Validate(); err == nil {
		t.Fatal("missing directory URL should fail")
	}

	c = validBase()
	c.TLSMode = TLSPlain
	if err := c.Validate(); err == nil {
		t.Fatal("plain without plain bind should fail")
	}
	c.AllowPlainBind = true
	c.LDAPURL = "ldap://localhost:389"
	if err := c.Validate(); err != nil {
		t.Fatalf("plain+allow should pass: %v", err)
	}

	c = validBase()
	c.AdminUID = ""
	if err := c.Validate(); err == nil {
		t.Fatal("missing admin uid should fail")
	}

	c = validBase()
	c.LogLevel = "verbose"
	if err := c.Validate(); err == nil {
		t.Fatal("unknown log_level should fail")
	}
	for _, lvl := range []string{"debug", "info", "warn", "error", ""} {
		c = validBase()
		c.LogLevel = lvl
		if err := c.Validate(); err != nil {
			t.Fatalf("log_level %q rejected: %v", lvl, err)
		}
	}
	if Default().LogLevel != "info" {
		t.Fatalf("default log_level = %q, want info", Default().LogLevel)
	}
}

func TestValidateUserAttrs(t *testing.T) {
	c := validBase()
	c.UserAttrs = []UserAttr{
		{Attr: "telephoneNumber", LabelDE: "Telefon", LabelEN: "Phone"},
		{Attr: "departmentNumber", Required: true},
	}
	c.UserExtraClasses = []string{"policePerson"}
	if err := c.Validate(); err != nil {
		t.Fatalf("valid attribute config rejected: %v", err)
	}

	for _, bad := range []UserAttr{
		{Attr: "uid"},              // reserved
		{Attr: "mail"},             // collides with mail_attr
		{Attr: "userPassword"},     // reserved (case-insensitive)
		{Attr: "invalid attr"},     // bad charset
		{Attr: ""},                 // empty
		{Attr: "1telephoneNumber"}, // must start with a letter
	} {
		c := validBase()
		c.UserAttrs = []UserAttr{bad}
		if err := c.Validate(); err == nil {
			t.Fatalf("attribute %q should be rejected", bad.Attr)
		}
	}

	c = validBase()
	c.UserAttrs = []UserAttr{{Attr: "st"}, {Attr: "ST"}}
	if err := c.Validate(); err == nil {
		t.Fatal("duplicate attribute (case-insensitive) should be rejected")
	}

	c = validBase()
	c.UserExtraClasses = []string{"bad class"}
	if err := c.Validate(); err == nil {
		t.Fatal("invalid extra classes name should be rejected")
	}
}

func TestValidateUserAttrOptions(t *testing.T) {
	c := validBase()
	c.UserAttrs = []UserAttr{{
		Attr: "destinationIndicator",
		Options: []UserAttrOption{
			{Value: "", LabelDE: "Alle"},
			{Value: "HideExternally", LabelDE: "Nur lokal"},
			{Value: "HideCompletely", LabelDE: "Keine Suche"},
		},
	}}
	if err := c.Validate(); err != nil {
		t.Fatalf("valid options rejected: %v", err)
	}

	c = validBase()
	c.UserAttrs = []UserAttr{{
		Attr: "destinationIndicator",
		Options: []UserAttrOption{
			{Value: "HideExternally"},
			{Value: "HideExternally"},
		},
	}}
	if err := c.Validate(); err == nil {
		t.Fatal("duplicate option value should be rejected")
	}
}

func TestValidateUserAttrDefault(t *testing.T) {
	opts := []UserAttrOption{{Value: "ShowEverywhere"}, {Value: "HideExternally"}}

	c := validBase()
	c.UserAttrs = []UserAttr{{Attr: "destinationIndicator", Default: "ShowEverywhere", Options: opts}}
	if err := c.Validate(); err != nil {
		t.Fatalf("default naming a configured option rejected: %v", err)
	}

	c = validBase()
	c.UserAttrs = []UserAttr{{Attr: "destinationIndicator", Default: "HideCompletely", Options: opts}}
	if err := c.Validate(); err == nil {
		t.Fatal("default outside the options should be rejected")
	}

	c = validBase()
	c.UserAttrs = []UserAttr{{Attr: "title", Default: "x"}}
	if err := c.Validate(); err == nil {
		t.Fatal("default without options should be rejected")
	}
}

func TestUserAttrOptionLabelAndHasOption(t *testing.T) {
	a := UserAttr{Attr: "destinationIndicator", Options: []UserAttrOption{
		{Value: "", LabelDE: "Alle", LabelEN: "All"},
		{Value: "HideExternally", LabelDE: "Nur lokal"},
	}}
	if !a.HasOption("") || !a.HasOption("HideExternally") {
		t.Fatal("HasOption should match configured values")
	}
	if a.HasOption("HideCompletely") {
		t.Fatal("HasOption should reject an unconfigured value")
	}
	if a.Options[1].Label("en") != "Nur lokal" {
		t.Fatal("UserAttrOption.Label should fall back to the other language")
	}
}

func TestUserAttrLabel(t *testing.T) {
	a := UserAttr{Attr: "st", LabelDE: "Bundesland", LabelEN: "State"}
	if a.Label("de") != "Bundesland" || a.Label("en") != "State" {
		t.Fatal("Label lang selection broken")
	}
	if (UserAttr{Attr: "st", LabelDE: "Bundesland"}).Label("en") != "Bundesland" {
		t.Fatal("Label fallback to other language broken")
	}
	if (UserAttr{Attr: "st"}).Label("de") != "st" {
		t.Fatal("Label fallback to attr name broken")
	}
}

func TestUserIDAttr(t *testing.T) {
	c := validBase()
	if c.UserIDAttr != "uid" {
		t.Fatalf("default UserIDAttr = %q, want uid", c.UserIDAttr)
	}

	c.UserIDAttr = "cn"
	if err := c.Validate(); err != nil {
		t.Fatalf("naming attribute=cn should validate: %v", err)
	}
	if got := c.UserDN("felix"); got != "cn=felix,ou=people,dc=example,dc=org" {
		t.Fatalf("UserDN with cn id attr = %q", got)
	}
	if got := c.AdminBindDN(); got != "cn=admin,ou=people,dc=example,dc=org" {
		t.Fatalf("derived AdminBindDN with cn id attr = %q", got)
	}

	c.UserIDAttr = "mail"
	if err := c.Validate(); err == nil {
		t.Fatal("naming attribute other than uid/cn should be rejected")
	}
}

func TestEscapeDNValue(t *testing.T) {
	c := validBase()
	cases := []struct{ in, want string }{
		{"alice", "alice"},
		{"a,b", `a\,b`},
		{`a"b`, `a\"b`},
		{"a+b", `a\+b`},
		{"a;b", `a\;b`},
		{"a<b>", `a\<b\>`},
		{`a\b`, `a\\b`},
		{" alice", `\ alice`},
		{"alice ", `alice\ `},
		{"#alice", `\#alice`},
		{"mid#dle", "mid#dle"}, // '#' only special when leading
	}
	for _, tc := range cases {
		want := "uid=" + tc.want + ",ou=people,dc=example,dc=org"
		if got := c.UserDN(tc.in); got != want {
			t.Errorf("UserDN(%q) = %q, want %q", tc.in, got, want)
		}
	}
}

func TestLDAPIOverridesTLS(t *testing.T) {
	c := validBase()
	c.LDAPURL = "ldapi:///var/run/ldapi"
	// tls mode stays at its default (ldaps) and plain bind is false;
	// for ldapi both must be ignored, so Validate must still pass.
	if !c.IsLDAPI() {
		t.Fatal("IsLDAPI should be true for ldapi:// url")
	}
	if err := c.Validate(); err != nil {
		t.Fatalf("ldapi config should validate despite tls mode and plain bind: %v", err)
	}

	// A non-ldapi url with the same (mismatching) tls mode must still fail.
	c2 := validBase()
	c2.LDAPURL = "ldap://localhost:389"
	c2.TLSMode = TLSLDAPS
	if err := c2.Validate(); err == nil {
		t.Fatal("tls mode=ldaps with ldap:// scheme should fail")
	}
}

func TestDNHelpers(t *testing.T) {
	c := validBase()
	if got := c.UserDN("alice"); got != "uid=alice,ou=people,dc=example,dc=org" {
		t.Fatalf("UserDN = %q", got)
	}
	if got := c.GroupDN("devs"); got != "cn=devs,ou=groups,dc=example,dc=org" {
		t.Fatalf("GroupDN = %q", got)
	}
	if got := c.UserRDN("alice"); got != "uid=alice" {
		t.Fatalf("UserRDN = %q", got)
	}
	if got := c.HomeDir("alice"); got != "/home/alice" {
		t.Fatalf("HomeDir = %q", got)
	}
	if !c.IsAdminUID("admin") || !c.IsAdminUID("ADMIN") || c.IsAdminUID("alice") {
		t.Fatal("IsAdminUID mismatch")
	}
	if got := c.AdminBindDN(); got != "uid=admin,ou=people,dc=example,dc=org" {
		t.Fatalf("AdminBindDN (derived) = %q", got)
	}
	c.AdminDN = "cn=admin,dc=example,dc=org"
	if got := c.AdminBindDN(); got != "cn=admin,dc=example,dc=org" {
		t.Fatalf("AdminBindDN (explicit) = %q", got)
	}
}

func TestTrustedProxies(t *testing.T) {
	c := validBase()
	if p, err := c.TrustedProxyPrefixes(); err != nil || len(p) != 0 {
		t.Fatalf("default trusted proxies = %v, %v; want empty", p, err)
	}

	c.TrustedProxies = []string{"10.0.0.0/8", " 192.0.2.10 ", "2001:db8::1", "10.1.2.3/16"}
	if err := c.Validate(); err != nil {
		t.Fatalf("valid trusted proxies rejected: %v", err)
	}
	p, _ := c.TrustedProxyPrefixes()
	want := []string{"10.0.0.0/8", "192.0.2.10/32", "2001:db8::1/128", "10.1.0.0/16"}
	for i, w := range want {
		if p[i].String() != w {
			t.Errorf("prefix %d = %s, want %s", i, p[i], w)
		}
	}

	for _, bad := range []string{"", "not-an-ip", "10.0.0.0/33", "10.0.0.1:80"} {
		c := validBase()
		c.TrustedProxies = []string{bad}
		if err := c.Validate(); err == nil {
			t.Errorf("trusted proxies %q should fail", bad)
		}
	}
}

func TestTrustedProxiesEnv(t *testing.T) {
	t.Setenv("WEFT_TRUSTED_PROXIES", "10.0.0.0/8, ,192.0.2.10")
	c, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	if len(c.TrustedProxies) != 2 || c.TrustedProxies[0] != "10.0.0.0/8" || c.TrustedProxies[1] != "192.0.2.10" {
		t.Fatalf("WEFT_TRUSTED_PROXIES parsed as %q", c.TrustedProxies)
	}
}

func TestActivation(t *testing.T) {
	c := validBase()
	if c.ActivationEnabled() {
		t.Fatal("activation must be off without a secret")
	}
	if got := c.ActivationLinkTTL.D(); got != 7*24*time.Hour {
		t.Fatalf("default activation link ttl = %v, want 168h", got)
	}

	c.ActivationSecret = strings.Repeat("k", MinActivationSecretLength-1)
	if err := c.Validate(); err == nil {
		t.Fatal("a short activation secret should fail")
	}
	c.ActivationSecret = strings.Repeat("k", MinActivationSecretLength)
	if err := c.Validate(); err != nil {
		t.Fatalf("a %d-character secret should pass: %v", MinActivationSecretLength, err)
	}
	if !c.ActivationEnabled() {
		t.Fatal("activation must be on with a secret")
	}

	c.ActivationLinkTTL = 0
	if err := c.Validate(); err == nil {
		t.Fatal("activation link ttl = 0 should fail")
	}
	// The TTL is irrelevant, and so unchecked, while the feature is off.
	c.ActivationSecret = ""
	if err := c.Validate(); err != nil {
		t.Fatalf("ttl without a secret should not matter: %v", err)
	}
}

func TestActivationMarker(t *testing.T) {
	c := validBase()
	c.ActivationSecret = strings.Repeat("k", MinActivationSecretLength)
	if c.ActivationMarkerEnabled() {
		t.Fatal("no marker without activation marker attribute")
	}
	c.ActivationMarkerAttr = "businessCategory"
	if err := c.Validate(); err != nil {
		t.Fatalf("a plain attribute should pass: %v", err)
	}
	if !c.ActivationMarkerEnabled() {
		t.Fatal("marker must be on with a secret and an attribute")
	}

	c.UserAttrs = []UserAttr{{Attr: "title"}}
	c.MailAliasAttr = "mailAlternateAddress"
	for _, attr := range []string{
		"business category", "1st", // not attribute names
		"userPassword", "UID", "objectClass", "memberUid", // built in
		"Mail", "mailalternateaddress", // the mail attributes
		"Title", // a attribute
	} {
		c.ActivationMarkerAttr = attr
		if err := c.Validate(); err == nil {
			t.Errorf("activation marker attribute = %q should fail", attr)
		}
	}

	// naming attribute = "cn" makes cn the naming attribute, uid an ordinary one.
	c.UserIDAttr = "cn"
	c.ActivationMarkerAttr = "cn"
	if err := c.Validate(); err == nil {
		t.Error("the naming attribute must not be the marker")
	}

	// Like the TTL, the attribute is neither used nor checked while the
	// feature is off.
	c.ActivationSecret = ""
	c.ActivationMarkerAttr = "not an attribute"
	if err := c.Validate(); err != nil {
		t.Fatalf("a marker without a secret should not matter: %v", err)
	}
	if c.ActivationMarkerEnabled() {
		t.Fatal("no marker while activation links are off")
	}
}

func TestTestUserMailDomain(t *testing.T) {
	c := validBase()
	if err := c.Validate(); err != nil {
		t.Fatalf("no domain is fine: %v", err)
	}
	for _, d := range []string{"example.org", "test.my-org.example", "a1.b2.c3"} {
		c.TestUserMailDomain = d
		if err := c.Validate(); err != nil {
			t.Errorf("test users mail domain = %q should pass: %v", d, err)
		}
	}
	for _, d := range []string{"localhost", "Example.org", "@example.org", "example.org.", "-a.example", "ex ample.org", "user@example.org"} {
		c.TestUserMailDomain = d
		if err := c.Validate(); err == nil {
			t.Errorf("test users mail domain = %q should fail", d)
		}
	}

	t.Setenv("WEFT_TEST_USER_MAIL_DOMAIN", "example.net")
	loaded, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	if loaded.TestUserMailDomain != "example.net" {
		t.Fatalf("env not applied: %q", loaded.TestUserMailDomain)
	}
}

func TestActivationEnv(t *testing.T) {
	t.Setenv("WEFT_ACTIVATION_SECRET", strings.Repeat("s", 40))
	t.Setenv("WEFT_ACTIVATION_LINK_TTL", "48h")
	t.Setenv("WEFT_ACTIVATION_MARKER_ATTR", "businessCategory")
	c, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	if c.ActivationSecret != strings.Repeat("s", 40) || c.ActivationLinkTTL.D() != 48*time.Hour {
		t.Fatalf("env not applied: ttl=%v", c.ActivationLinkTTL.D())
	}
	if c.ActivationMarkerAttr != "businessCategory" {
		t.Fatalf("env not applied: marker=%q", c.ActivationMarkerAttr)
	}

	t.Setenv("WEFT_ACTIVATION_LINK_TTL", "soon")
	if _, err := Load(""); err == nil {
		t.Fatal("a malformed WEFT_ACTIVATION_LINK_TTL should fail")
	}
}

func TestIsAdminEntry(t *testing.T) {
	c := Default()
	c.BaseDN = "dc=example,dc=org"
	// Derived admin dn: the admin's entry is the people entry of admin uid.
	if !c.IsAdminEntry("admin") || !c.IsAdminEntry("Admin") {
		t.Error("the admin uid must count as the admin entry")
	}
	if c.IsAdminEntry("alice") {
		t.Error("an ordinary user must not count as the admin entry")
	}
	// An explicit admin dn may name a people entry under another uid.
	c.AdminDN = "uid=root,ou=people,dc=example,dc=org"
	if !c.IsAdminEntry("root") || !c.IsAdminEntry("admin") {
		t.Error("both the entry admin dn names and the admin uid are the admin's")
	}
	// A rootdn outside the people OU is nobody's user entry.
	c.AdminDN = "cn=admin,dc=example,dc=org"
	if c.IsAdminEntry("root") || c.IsAdminEntry("alice") {
		t.Error("no user entry is the admin's when admin dn lies elsewhere")
	}
}
