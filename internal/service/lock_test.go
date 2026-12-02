package service

import (
	"context"
	"errors"
	"testing"

	"weft/internal/directory"
)

func TestSetLocked(t *testing.T) {
	s, f, admin := activationSetup(t)
	ctx := context.Background()
	if _, _, err := s.CreateUser(ctx, admin, NewUser{UID: "alice", CN: "alice", SN: "alice", Password: "pw-alice"}); err != nil {
		t.Fatal(err)
	}

	if err := s.SetLocked(ctx, admin, "alice", true); err != nil {
		t.Fatalf("lock: %v", err)
	}
	if canBind(f, "alice", "pw-alice") {
		t.Fatal("a locked account must not bind")
	}
	if u, err := admin.GetUser(ctx, "alice"); err != nil || !u.Locked {
		t.Fatalf("locked user: %+v, %v", u, err)
	}
	if err := s.SetLocked(ctx, admin, "alice", false); err != nil {
		t.Fatalf("unlock: %v", err)
	}
	if !canBind(f, "alice", "pw-alice") {
		t.Fatal("the password from before the lock must bind again")
	}

	if err := s.SetLocked(ctx, admin, "nobody", true); !errors.Is(err, directory.ErrNotFound) {
		t.Fatalf("unknown uid: got %v, want ErrNotFound", err)
	}
}

// Locking the entry the admin logs in with would shut the admin out. Unlocking
// it stays possible, in case another tool locked it.
func TestSetLockedSparesTheAdmin(t *testing.T) {
	s, f, admin := activationSetup(t)
	ctx := context.Background()
	f.AddUser(directoryUser(s.cfg.AdminUID), "pw")
	if err := s.SetLocked(ctx, admin, s.cfg.AdminUID, true); !errors.Is(err, ErrAdminEntry) {
		t.Fatalf("lock the admin uid: got %v, want ErrAdminEntry", err)
	}
	if !canBind(f, s.cfg.AdminUID, "pw") {
		t.Fatal("the admin entry must be untouched")
	}
	if err := s.SetLocked(ctx, admin, s.cfg.AdminUID, false); err != nil {
		t.Fatalf("unlock the admin uid: %v", err)
	}

	f.AddUser(directoryUser("root"), "pw")
	s.cfg.AdminDN = s.cfg.UserDN("root")
	if err := s.SetLocked(ctx, admin, "root", true); !errors.Is(err, ErrAdminEntry) {
		t.Fatalf("lock the entry admin_dn names: got %v, want ErrAdminEntry", err)
	}
}

// A user cannot lock or unlock anybody, themselves included.
func TestSetLockedNeedsAdmin(t *testing.T) {
	s, f, admin := activationSetup(t)
	ctx := context.Background()
	if _, _, err := s.CreateUser(ctx, admin, NewUser{UID: "alice", CN: "alice", SN: "alice", Password: "pw-alice"}); err != nil {
		t.Fatal(err)
	}
	alice, err := f.BindUser(ctx, "alice", "pw-alice")
	if err != nil {
		t.Fatal(err)
	}
	for _, locked := range []bool{true, false} {
		if err := s.SetLocked(ctx, alice, "alice", locked); !errors.Is(err, directory.ErrPermission) {
			t.Fatalf("SetLocked(%v) as the user: got %v, want ErrPermission", locked, err)
		}
	}
}
