package directory

import (
	"errors"
	"reflect"
	"testing"
)

func TestLockPassword(t *testing.T) {
	const crypt = "{CRYPT}$2b$12$abcdefghijklmnopqrstuuJ3k0bXxyzABCDEFGHIJKLMNOPQRSTUVW"
	locked, err := LockPassword([]string{crypt}, LdapdLockSchemes)
	if err != nil {
		t.Fatalf("LockPassword: %v", err)
	}
	want := "{CRYPT}!$2b$12$abcdefghijklmnopqrstuuJ3k0bXxyzABCDEFGHIJKLMNOPQRSTUVW"
	if len(locked) != 1 || locked[0] != want {
		t.Fatalf("locked = %q, want %q", locked, want)
	}
	if !PasswordLocked(locked) {
		t.Error("locked value is not reported as locked")
	}
	if PasswordLocked([]string{crypt}) {
		t.Error("plain value is reported as locked")
	}
	// Unlocking gives back exactly what was there before.
	if got := UnlockPassword(locked); !reflect.DeepEqual(got, []string{crypt}) {
		t.Errorf("unlocked = %q, want %q", got, crypt)
	}
}

func TestLockPasswordIsIdempotent(t *testing.T) {
	once, err := LockPassword([]string{"{SSHA}c29tZWhhc2hzb21lc2FsdA=="}, LdapdLockSchemes)
	if err != nil {
		t.Fatal(err)
	}
	twice, err := LockPassword(once, LdapdLockSchemes)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(once, twice) {
		t.Errorf("second lock changed the value: %q -> %q", once, twice)
	}
	plain := []string{"{SSHA}c29tZWhhc2hzb21lc2FsdA=="}
	if got := UnlockPassword(plain); !reflect.DeepEqual(got, plain) {
		t.Errorf("unlocking a plain value changed it: %q", got)
	}
}

func TestLockPasswordKeepsSchemeSpelling(t *testing.T) {
	locked, err := LockPassword([]string{"{crypt}$2b$10$x"}, LdapdLockSchemes)
	if err != nil {
		t.Fatal(err)
	}
	if locked[0] != "{crypt}!$2b$10$x" {
		t.Errorf("locked = %q", locked[0])
	}
}

func TestLockPasswordRefuses(t *testing.T) {
	cases := []struct {
		name   string
		values []string
		want   error
	}{
		{"no password", nil, ErrNoPassword},
		{"cleartext", []string{"secret"}, ErrPasswordFormat},
		{"sasl passthrough", []string{"{SASL}alice@EXAMPLE.ORG"}, ErrPasswordFormat},
		{"unknown scheme", []string{"{PBKDF2-SHA256}10000$c2FsdA$aGFzaA"}, ErrPasswordFormat},
		{"empty scheme", []string{"{}x"}, ErrPasswordFormat},
		// One value weft cannot lock keeps the whole entry untouched.
		{"mixed", []string{"{CRYPT}$2b$10$x", "secret"}, ErrPasswordFormat},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := LockPassword(tc.values, OpenLDAPLockSchemes)
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if got != nil {
				t.Errorf("values returned alongside the error: %q", got)
			}
		})
	}
}

func TestPasswordLockedNeedsEveryValue(t *testing.T) {
	if PasswordLocked(nil) {
		t.Error("an entry without a password counts as locked")
	}
	// One value that still binds leaves the account open.
	if PasswordLocked([]string{"{CRYPT}!$2b$10$x", "{SSHA}abc"}) {
		t.Error("partly locked entry counts as locked")
	}
	if !PasswordLocked([]string{"{CRYPT}!$2b$10$x", "{SSHA}!abc"}) {
		t.Error("fully locked entry does not count as locked")
	}
	// A cleartext password that happens to start with "!" is not a lock.
	if PasswordLocked([]string{"!secret"}) {
		t.Error("cleartext value counts as locked")
	}
}

// ldapd verifies three schemes as hashes and takes everything else for
// cleartext, so there a value in any other scheme must not pass for locked.
func TestLockSchemesDependOnTheServer(t *testing.T) {
	argon := []string{"{ARGON2}$argon2id$v=19$m=65536,t=2,p=1$c2FsdA$aGFzaA"}
	if _, err := LockPassword(argon, LdapdLockSchemes); !errors.Is(err, ErrPasswordFormat) {
		t.Errorf("ldapd: err = %v, want ErrPasswordFormat", err)
	}
	got, err := LockPassword(argon, OpenLDAPLockSchemes)
	if err != nil || got[0] != "{ARGON2}!$argon2id$v=19$m=65536,t=2,p=1$c2FsdA$aGFzaA" {
		t.Errorf("openldap: %q, %v", got, err)
	}
	if _, err := LockPassword([]string{"{BSDAUTH}alice#ldap"}, LdapdLockSchemes); !errors.Is(err, ErrPasswordFormat) {
		t.Errorf("{BSDAUTH}: err = %v, want ErrPasswordFormat", err)
	}
}
