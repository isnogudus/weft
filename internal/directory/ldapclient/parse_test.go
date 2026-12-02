package ldapclient

import (
	"testing"
	"time"

	"github.com/go-ldap/ldap/v3"

	"weft/internal/config"
	"weft/internal/directory"
)

// A server answers with its own spelling of attribute names -- OpenLDAP with
// the schema's, ldapd with whatever the entry was written with. Neither has to
// match the spelling in weft's config, and LDAP says case does not matter.
func TestParseUserIgnoresAttributeNameCase(t *testing.T) {
	cfg := config.Default()
	cfg.BaseDN = "dc=example,dc=org"
	cfg.ActivationSecret = "test-activation-secret-0123456789abcdef"
	cfg.ActivationMarkerAttr = "businesscategory" // the schema spells it businessCategory
	cfg.UserAttrs = []config.UserAttr{{Attr: "employeetype"}}
	c := &conn{d: &Directory{cfg: cfg}, admin: true}

	expires := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	e := ldap.NewEntry("uid=alice,ou=people,dc=example,dc=org", map[string][]string{
		"objectclass":      {"top", "person", "organizationalPerson", "inetOrgPerson", "PosixAccount"},
		"UID":              {"alice"},
		"CN":               {"Alice Example"},
		"SN":               {"Example"},
		"givenname":        {"Alice"},
		"uidnumber":        {"10001"},
		"gidnumber":        {"20000"},
		"homedirectory":    {"/home/alice"},
		"Mail":             {"alice@example.org"},
		"employeeType":     {"staff"},
		"businessCategory": {"retail", directory.ActivationMarker(expires)},
		"userpassword":     {"{CRYPT}!$2b$10$abcdefghijklmnopqrstuv"},
	})
	u := c.parseUser(e)

	if u.UID != "alice" || u.CN != "Alice Example" || u.SN != "Example" || u.GivenName != "Alice" {
		t.Errorf("names: %+v", u)
	}
	if u.POSIX == nil || u.POSIX.UIDNumber != 10001 || u.POSIX.HomeDirectory != "/home/alice" {
		t.Errorf("posix profile: %+v", u.POSIX)
	}
	if u.Mail == nil || u.Mail.Mail != "alice@example.org" {
		t.Errorf("mail: %+v", u.Mail)
	}
	if u.Extra["employeetype"] != "staff" {
		t.Errorf("extra attribute: %+v", u.Extra)
	}
	if !u.ActivationExpires.Equal(expires) {
		t.Errorf("activation marker: got %v, want %v", u.ActivationExpires, expires)
	}
	if !u.Locked {
		t.Error("lock not read from userPassword")
	}
}

// Only the admin's connection asks for userPassword; a user's own view of an
// entry carries no lock state and no request for the hash.
func TestUserSearchAttrs(t *testing.T) {
	cfg := config.Default()
	cfg.ActivationSecret = "test-activation-secret-0123456789abcdef"
	cfg.ActivationMarkerAttr = "businessCategory"
	d := &Directory{cfg: cfg}

	admin := (&conn{d: d, admin: true}).userSearchAttrs()
	if !hasValue(admin, "userPassword") || !hasValue(admin, "businessCategory") {
		t.Errorf("admin search attrs: %v", admin)
	}
	user := (&conn{d: d}).userSearchAttrs()
	if hasValue(user, "userPassword") {
		t.Errorf("a user's search must not ask for userPassword: %v", user)
	}
}
