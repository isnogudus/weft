package server

import (
	"net/http"
	"strings"
	"testing"

	"weft/internal/directory"
)

func lock(t *testing.T, admin *client, uid string) {
	t.Helper()
	if resp, b := admin.do(http.MethodPost, "/api/users/"+uid+"/lock", nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("lock %s: %d %s", uid, resp.StatusCode, b)
	}
}

func unlock(t *testing.T, admin *client, uid string) {
	t.Helper()
	if resp, b := admin.do(http.MethodPost, "/api/users/"+uid+"/unlock", nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("unlock %s: %d %s", uid, resp.StatusCode, b)
	}
}

func createWithPassword(t *testing.T, admin *client, uid, pw string) {
	t.Helper()
	if resp, b := admin.do(http.MethodPost, "/api/users", createUserReq{UID: uid, CN: uid, SN: uid, Password: pw}); resp.StatusCode != http.StatusCreated {
		t.Fatalf("create %s: %d %s", uid, resp.StatusCode, b)
	}
}

// A locked account cannot log in; unlocking brings back the very password it
// had before, without anyone having to know it.
func TestLockAndUnlockKeepThePassword(t *testing.T) {
	ts := activationTestServer(t, nil)
	admin := adminClient(t, ts)
	createWithPassword(t, admin, "alice", "pw-alice")
	createWithPassword(t, admin, "bob", "pw-bob")

	if getUser(t, admin, "alice").Locked {
		t.Fatal("a new account must not be locked")
	}
	lock(t, admin, "alice")
	if !getUser(t, admin, "alice").Locked {
		t.Fatal("alice should be reported as locked")
	}
	if code := newClient(t, ts.URL).login("alice", "pw-alice"); code != http.StatusUnauthorized {
		t.Fatalf("login while locked: %d, want 401", code)
	}
	if code := newClient(t, ts.URL).login("bob", "pw-bob"); code != http.StatusOK {
		t.Fatalf("bob is not locked: %d", code)
	}

	l := listUsers(t, admin, "")
	if l.Counts.Locked != 1 {
		t.Fatalf("locked count = %d, want 1", l.Counts.Locked)
	}
	only := listUsers(t, admin, "?locked=1")
	if only.Total != 1 || only.Users[0].UID != "alice" || !only.Users[0].Locked {
		t.Fatalf("locked=1: %+v", only)
	}

	lock(t, admin, "alice") // locking twice changes nothing
	unlock(t, admin, "alice")
	if getUser(t, admin, "alice").Locked {
		t.Fatal("alice should no longer be locked")
	}
	if code := newClient(t, ts.URL).login("alice", "pw-alice"); code != http.StatusOK {
		t.Fatalf("login with the old password after unlock: %d", code)
	}
	unlock(t, admin, "alice") // as does unlocking twice
	if code := newClient(t, ts.URL).login("alice", "pw-alice"); code != http.StatusOK {
		t.Fatalf("login after a second unlock: %d", code)
	}
}

// A session that was open when the account got locked stops working: weft
// binds to the directory for every request.
func TestLockEndsOpenSessions(t *testing.T) {
	ts := activationTestServer(t, nil)
	admin := adminClient(t, ts)
	createWithPassword(t, admin, "alice", "pw-alice")
	alice := newClient(t, ts.URL)
	if code := alice.login("alice", "pw-alice"); code != http.StatusOK {
		t.Fatalf("login: %d", code)
	}
	lock(t, admin, "alice")
	if resp, _ := alice.do(http.MethodGet, "/api/me/profile", nil); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("profile of a locked user: %d, want 401", resp.StatusCode)
	}
}

// A new password or a new link replaces what the lock is kept in, so either
// one unlocks the account.
func TestNewCredentialEndsLock(t *testing.T) {
	ts := markerTestServer(t, nil)
	admin := adminClient(t, ts)
	createWithPassword(t, admin, "alice", "pw-alice")
	lock(t, admin, "alice")
	if resp, b := admin.do(http.MethodPost, "/api/users/alice/password", passwordReq{NewPassword: "pw-new"}); resp.StatusCode != http.StatusOK {
		t.Fatalf("reset: %d %s", resp.StatusCode, b)
	}
	if getUser(t, admin, "alice").Locked {
		t.Fatal("a new password should have ended the lock")
	}
	if code := newClient(t, ts.URL).login("alice", "pw-new"); code != http.StatusOK {
		t.Fatalf("login with the new password: %d", code)
	}

	// A pending activation can be locked too: the link is dead until unlock.
	act := createPending(t, admin, "bob")
	lock(t, admin, "bob")
	if resp, _, _ := activate(t, ts, "bob", act.Token); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("activation while locked: %d, want 401", resp.StatusCode)
	}
	if got := getUser(t, admin, "bob"); !got.Locked || got.PendingActivation == nil {
		t.Fatalf("bob should be locked and pending: %+v", got)
	}
	unlock(t, admin, "bob")
	if resp, _, _ := activate(t, ts, "bob", act.Token); resp.StatusCode != http.StatusOK {
		t.Fatalf("activation after unlock: %d", resp.StatusCode)
	}
}

func TestLockSurvivesRename(t *testing.T) {
	ts := activationTestServer(t, nil)
	admin := adminClient(t, ts)
	createWithPassword(t, admin, "alice", "pw-alice")
	lock(t, admin, "alice")
	if resp, b := admin.do(http.MethodPost, "/api/users/alice/rename", map[string]string{"newUid": "alicia"}); resp.StatusCode != http.StatusOK {
		t.Fatalf("rename: %d %s", resp.StatusCode, b)
	}
	if !getUser(t, admin, "alicia").Locked {
		t.Fatal("the lock should travel with the entry")
	}
	unlock(t, admin, "alicia")
	if code := newClient(t, ts.URL).login("alicia", "pw-alice"); code != http.StatusOK {
		t.Fatalf("login after rename and unlock: %d", code)
	}
}

func TestLockRefusals(t *testing.T) {
	ts, f := markerFake(t)
	admin := adminClient(t, ts)
	createWithPassword(t, admin, "alice", "pw-alice")

	check := func(what, path string, wantStatus int, wantMsg string) {
		t.Helper()
		resp, b := admin.do(http.MethodPost, path, nil)
		if resp.StatusCode != wantStatus || !strings.Contains(string(b), wantMsg) {
			t.Fatalf("%s: %d %s, want %d %q", what, resp.StatusCode, b, wantStatus, wantMsg)
		}
	}
	check("unknown user", "/api/users/nobody/lock", http.StatusNotFound, "not found")
	check("unknown user", "/api/users/nobody/unlock", http.StatusNotFound, "not found")

	// The admin would shut themselves out.
	f.AddUser(directory.User{UID: "admin", CN: "admin", SN: "admin"}, "pw")
	check("admin entry", "/api/users/admin/lock", http.StatusForbidden, adminEntryMsg)

	// Nothing to lock, and nothing weft could safely lock.
	f.SetUserPasswordValue("alice", "")
	check("no password", "/api/users/alice/lock", http.StatusConflict, noPasswordMsg)
	f.SetUserPasswordValue("alice", "cleartext")
	check("cleartext password", "/api/users/alice/lock", http.StatusConflict, passwordFormatMsg)
	f.SetUserPasswordValue("alice", "{SASL}alice@EXAMPLE.ORG")
	check("pass-through password", "/api/users/alice/lock", http.StatusConflict, passwordFormatMsg)

	// Only the admin locks and unlocks.
	createWithPassword(t, admin, "bob", "pw-bob")
	bob := newClient(t, ts.URL)
	if code := bob.login("bob", "pw-bob"); code != http.StatusOK {
		t.Fatalf("login: %d", code)
	}
	for _, path := range []string{"/api/users/alice/lock", "/api/users/bob/unlock"} {
		if resp, _ := bob.do(http.MethodPost, path, nil); resp.StatusCode != http.StatusForbidden {
			t.Fatalf("%s as a user: %d, want 403", path, resp.StatusCode)
		}
	}
}

// A user's own view of their entry says nothing about a lock: the flag is
// read from userPassword, which only the admin's connection asks for.
func TestLockedIsAdminOnly(t *testing.T) {
	ts := activationTestServer(t, nil)
	admin := adminClient(t, ts)
	createWithPassword(t, admin, "alice", "pw-alice")
	alice := newClient(t, ts.URL)
	if code := alice.login("alice", "pw-alice"); code != http.StatusOK {
		t.Fatalf("login: %d", code)
	}
	resp, b := alice.do(http.MethodGet, "/api/me/profile", nil)
	if resp.StatusCode != http.StatusOK || strings.Contains(string(b), "locked") {
		t.Fatalf("profile: %d %s", resp.StatusCode, b)
	}
}
