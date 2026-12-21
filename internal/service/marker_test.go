package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"weft/internal/directory"
	"weft/internal/directory/fake"
)

// markerSetup is activationSetup with pending activations marked in the
// directory (activation marker attribute).
func markerSetup(t *testing.T) (*Service, *fake.Fake, directory.Conn) {
	t.Helper()
	s, f, admin := activationSetup(t)
	s.cfg.ActivationMarkerAttr = "businessCategory"
	f.SetActivationMarker(true)
	return s, f, admin
}

// marker returns what the directory records about uid's activation.
func marker(t *testing.T, c directory.Conn, uid string) time.Time {
	t.Helper()
	u, err := c.GetUser(context.Background(), uid)
	if err != nil {
		t.Fatal(err)
	}
	return u.ActivationExpires
}

func TestMarkerFollowsActivation(t *testing.T) {
	s, f, admin := markerSetup(t)
	ctx := context.Background()

	u, issued, err := s.CreateUser(ctx, admin, NewUser{UID: "alice", CN: "alice", SN: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	if !u.ActivationExpires.Equal(issued.Activation.Expires) {
		t.Fatalf("returned user: marker %v, link expires %v", u.ActivationExpires, issued.Activation.Expires)
	}
	if got := marker(t, admin, "alice"); !got.Equal(issued.Activation.Expires) {
		t.Fatalf("stored marker %v, link expires %v", got, issued.Activation.Expires)
	}

	if _, err := s.Activate(ctx, f, "alice", issued.Activation.Token); err != nil {
		t.Fatal(err)
	}
	if got := marker(t, admin, "alice"); !got.IsZero() {
		t.Fatalf("marker after activation: %v", got)
	}
}

// A user created with a password, or with a generated one, was never pending.
func TestMarkerOnlyForLinks(t *testing.T) {
	s, _, admin := markerSetup(t)
	ctx := context.Background()
	for uid, in := range map[string]NewUser{
		"bob":   {Password: "chosen-by-the-admin"},
		"carol": {GeneratePassword: true},
	} {
		in.UID, in.CN, in.SN = uid, uid, uid
		u, _, err := s.CreateUser(ctx, admin, in)
		if err != nil {
			t.Fatal(err)
		}
		if !u.ActivationExpires.IsZero() || !marker(t, admin, uid).IsZero() {
			t.Errorf("%s must not be marked as pending", uid)
		}
	}
}

func TestMarkerClearedByAdminPassword(t *testing.T) {
	s, f, admin := markerSetup(t)
	ctx := context.Background()
	act := createPending(t, s, admin, "alice")

	if err := s.SetPassword(ctx, admin, "alice", "set-by-the-admin"); err != nil {
		t.Fatal(err)
	}
	if got := marker(t, admin, "alice"); !got.IsZero() {
		t.Fatalf("marker after the admin set a password: %v", got)
	}
	if _, err := s.Activate(ctx, f, "alice", act.Token); !errors.Is(err, ErrActivationInvalid) {
		t.Fatalf("the link must be dead: %v", err)
	}
}

func TestMarkerFollowsReissue(t *testing.T) {
	s, _, admin := markerSetup(t)
	ctx := context.Background()
	if _, _, err := s.CreateUser(ctx, admin, NewUser{UID: "alice", CN: "alice", SN: "alice", Password: "forgotten"}); err != nil {
		t.Fatal(err)
	}

	first, err := s.IssueActivation(ctx, admin, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if got := marker(t, admin, "alice"); !got.Equal(first.Expires) {
		t.Fatalf("marker %v, link expires %v", got, first.Expires)
	}

	s.now = func() time.Time { return time.Now().Add(time.Hour) }
	second, err := s.IssueActivation(ctx, admin, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if !second.Expires.After(first.Expires) {
		t.Fatal("test setup: the second link should expire later")
	}
	if got := marker(t, admin, "alice"); !got.Equal(second.Expires) {
		t.Fatalf("marker %v, want the new link's expiry %v", got, second.Expires)
	}
}

func TestMarkerSurvivesProfileUpdate(t *testing.T) {
	s, _, admin := markerSetup(t)
	ctx := context.Background()
	act := createPending(t, s, admin, "alice")

	if _, err := s.UpdateUser(ctx, admin, NewUser{UID: "alice", CN: "Alice Example", SN: "Example"}); err != nil {
		t.Fatal(err)
	}
	if got := marker(t, admin, "alice"); !got.Equal(act.Expires) {
		t.Fatalf("marker after a profile update: %v, want %v", got, act.Expires)
	}
}

// Without activation marker attribute nothing is recorded: the link works as
// before and the directory knows nothing about it.
func TestNoMarkerWithoutAttribute(t *testing.T) {
	s, f, admin := activationSetup(t)
	ctx := context.Background()
	u, issued, err := s.CreateUser(ctx, admin, NewUser{UID: "alice", CN: "alice", SN: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	if !u.ActivationExpires.IsZero() || !marker(t, admin, "alice").IsZero() {
		t.Fatal("no marker may be kept without activation marker attribute")
	}
	if _, err := s.Activate(ctx, f, "alice", issued.Activation.Token); err != nil {
		t.Fatal(err)
	}
}

// The directory refuses users the marker attribute (the "by self" rule for it
// is missing): activation must still work, at the price of a stale marker.
func TestActivateWithoutMarkerWriteAccess(t *testing.T) {
	s, f, admin := markerSetup(t)
	f.SetSelfMarkerWrite(false)
	ctx := context.Background()
	act := createPending(t, s, admin, "alice")

	pw, err := s.Activate(ctx, f, "alice", act.Token)
	if err != nil {
		t.Fatalf("activation must not depend on the marker: %v", err)
	}
	if !canBind(f, "alice", pw) {
		t.Fatal("the activated password must bind")
	}
	if got := marker(t, admin, "alice"); !got.Equal(act.Expires) {
		t.Fatalf("marker = %v; the user could not have removed it", got)
	}
	// The admin can always clear it.
	if err := s.SetPassword(ctx, admin, "alice", "set-by-the-admin"); err != nil {
		t.Fatal(err)
	}
	if got := marker(t, admin, "alice"); !got.IsZero() {
		t.Fatalf("marker after the admin set a password: %v", got)
	}
}

// The uid is part of what a link's bind password is derived from, so a rename
// kills the link. With the marker weft knows there was one and replaces it.
func TestRenameReissuesPendingLink(t *testing.T) {
	s, f, admin := markerSetup(t)
	ctx := context.Background()
	old := createPending(t, s, admin, "alice")

	act, err := s.RenameUser(ctx, admin, "alice", "alicia")
	if err != nil {
		t.Fatal(err)
	}
	if act == nil || act.Token == old.Token {
		t.Fatalf("expected a new link, got %+v", act)
	}
	if got := marker(t, admin, "alicia"); !got.Equal(act.Expires) {
		t.Fatalf("marker %v, new link expires %v", got, act.Expires)
	}
	for _, uid := range []string{"alice", "alicia"} {
		if _, err := s.Activate(ctx, f, uid, old.Token); !errors.Is(err, ErrActivationInvalid) {
			t.Errorf("old link as %s: got %v, want ErrActivationInvalid", uid, err)
		}
	}
	pw, err := s.Activate(ctx, f, "alicia", act.Token)
	if err != nil {
		t.Fatal(err)
	}
	if !canBind(f, "alicia", pw) {
		t.Fatal("the password from the new link must bind")
	}
}

func TestRenameWithoutPendingLink(t *testing.T) {
	s, f, admin := markerSetup(t)
	ctx := context.Background()

	// An activated user keeps their password.
	if _, _, err := s.CreateUser(ctx, admin, NewUser{UID: "bob", CN: "bob", SN: "bob", Password: "bobs-password"}); err != nil {
		t.Fatal(err)
	}
	act, err := s.RenameUser(ctx, admin, "bob", "robert")
	if err != nil || act != nil {
		t.Fatalf("rename of an activated user: %+v, %v", act, err)
	}
	if !canBind(f, "robert", "bobs-password") {
		t.Fatal("a rename must not touch the password")
	}

	// An expired link is dead already: nothing to replace, and the marker
	// keeps saying that the account was never activated.
	expired := createPending(t, s, admin, "carol")
	s.now = func() time.Time { return expired.Expires.Add(time.Second) }
	act, err = s.RenameUser(ctx, admin, "carol", "caroline")
	if err != nil || act != nil {
		t.Fatalf("rename with an expired link: %+v, %v", act, err)
	}
	if got := marker(t, admin, "caroline"); !got.Equal(expired.Expires) {
		t.Fatalf("marker %v, want the expired link's %v", got, expired.Expires)
	}
}

// Without the marker weft cannot know about the link. The rename goes through
// and the link is lost silently -- the documented limitation.
func TestRenameWithoutMarker(t *testing.T) {
	s, f, admin := activationSetup(t)
	ctx := context.Background()
	old := createPending(t, s, admin, "alice")

	act, err := s.RenameUser(ctx, admin, "alice", "alicia")
	if err != nil || act != nil {
		t.Fatalf("rename: %+v, %v", act, err)
	}
	if _, err := s.Activate(ctx, f, "alicia", old.Token); !errors.Is(err, ErrActivationInvalid) {
		t.Fatalf("the old link cannot work under the new uid: %v", err)
	}
}

func TestRenameThatCannotReissue(t *testing.T) {
	s, f, admin := markerSetup(t)
	ctx := context.Background()
	createPending(t, s, admin, "alice")

	// The directory takes the rename and then refuses the new link, which
	// leaves the pending account without one.
	f.SetActivationFault(func(string) error { return errors.New("directory went away") })
	_, err := s.RenameUser(ctx, admin, "alice", "alicia")
	if !errors.Is(err, ErrRenamedWithoutLink) {
		t.Fatalf("got %v, want ErrRenamedWithoutLink", err)
	}
	if _, err := admin.GetUser(ctx, "alicia"); err != nil {
		t.Fatalf("the rename itself must have happened: %v", err)
	}
	f.SetActivationFault(nil)

	if _, err := s.RenameUser(ctx, admin, "nobody", "somebody"); !errors.Is(err, directory.ErrNotFound) {
		t.Fatalf("unknown uid: got %v, want ErrNotFound", err)
	}
	if _, err := s.RenameUser(ctx, admin, "alicia", "Not A Name"); err == nil {
		t.Fatal("an invalid new uid must be rejected")
	}
}

// The admin logs in by uid and binds as admin dn. Neither that entry nor that
// name may be the subject of a rename.
func TestRenameSparesTheAdmin(t *testing.T) {
	s, f, admin := markerSetup(t)
	ctx := context.Background()
	createPending(t, s, admin, "alice")
	f.AddUser(directoryUser(s.cfg.AdminUID), "pw")

	if _, err := s.RenameUser(ctx, admin, "alice", s.cfg.AdminUID); !errors.Is(err, ErrAdminUIDTaken) {
		t.Fatalf("rename onto the admin uid: got %v, want ErrAdminUIDTaken", err)
	}
	if _, err := admin.GetUser(ctx, "alice"); err != nil {
		t.Fatalf("alice must be untouched: %v", err)
	}
	if _, err := s.RenameUser(ctx, admin, s.cfg.AdminUID, "boss"); !errors.Is(err, ErrAdminEntry) {
		t.Fatalf("rename of the admin entry: got %v, want ErrAdminEntry", err)
	}
	if _, err := admin.GetUser(ctx, s.cfg.AdminUID); err != nil {
		t.Fatalf("the admin entry must be untouched: %v", err)
	}

	// admin dn may point at a people entry under another name than admin uid.
	f.AddUser(directoryUser("root"), "pw")
	s.cfg.AdminDN = s.cfg.UserDN("root")
	if _, err := s.RenameUser(ctx, admin, "root", "boss"); !errors.Is(err, ErrAdminEntry) {
		t.Fatalf("rename of the entry admin dn names: got %v, want ErrAdminEntry", err)
	}
}

// activatedAt returns what the directory notes about when uid was activated.
func activatedAt(t *testing.T, c directory.Conn, uid string) time.Time {
	t.Helper()
	u, err := c.GetUser(context.Background(), uid)
	if err != nil {
		t.Fatal(err)
	}
	return u.ActivatedAt
}

// Redeeming a link notes when that happened, in place of the "link
// outstanding" marker. The note outlives later password changes and ends with
// a new link.
func TestActivationTimeIsRecorded(t *testing.T) {
	s, f, admin := markerSetup(t)
	ctx := context.Background()
	act := createPending(t, s, admin, "alice")
	if got := activatedAt(t, admin, "alice"); !got.IsZero() {
		t.Fatalf("a pending account is not activated: %v", got)
	}

	at := time.Date(2026, 12, 2, 11, 4, 31, 0, time.UTC)
	s.now = func() time.Time { return at }
	pw, err := s.Activate(ctx, f, "alice", act.Token)
	if err != nil {
		t.Fatal(err)
	}
	if got := activatedAt(t, admin, "alice"); !got.Equal(at) {
		t.Fatalf("activated at %v, want %v", got, at)
	}
	if got := marker(t, admin, "alice"); !got.IsZero() {
		t.Fatalf("nothing is outstanding after activation: %v", got)
	}

	// The user changes their password, then the admin sets one: the account
	// was still activated when it was.
	alice, err := f.BindUser(ctx, "alice", pw)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetPassword(ctx, alice, "alice", "chosen-by-alice"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetPassword(ctx, admin, "alice", "set-by-the-admin"); err != nil {
		t.Fatal(err)
	}
	if got := activatedAt(t, admin, "alice"); !got.Equal(at) {
		t.Fatalf("after password changes: activated at %v, want %v", got, at)
	}

	// A new link puts the account back to waiting for its user.
	if _, err := s.IssueActivation(ctx, admin, "alice"); err != nil {
		t.Fatal(err)
	}
	if got := activatedAt(t, admin, "alice"); !got.IsZero() {
		t.Fatalf("after a new link: activated at %v, want none", got)
	}
	if marker(t, admin, "alice").IsZero() {
		t.Fatal("the new link should be noted as outstanding")
	}
}

// A password from the admin ends the pending state without the user ever
// having redeemed a link, so no activation is noted.
func TestAdminPasswordIsNotAnActivation(t *testing.T) {
	s, _, admin := markerSetup(t)
	ctx := context.Background()
	createPending(t, s, admin, "alice")
	if err := s.SetPassword(ctx, admin, "alice", "set-by-the-admin"); err != nil {
		t.Fatal(err)
	}
	if got := activatedAt(t, admin, "alice"); !got.IsZero() {
		t.Fatalf("activated at %v, want none", got)
	}
}

// Without the marker attribute, or without the right to write it, activation
// works and nothing is noted.
func TestActivationTimeNeedsTheMarker(t *testing.T) {
	ctx := context.Background()

	s, f, admin := activationSetup(t) // no activation marker attribute
	act := createPending(t, s, admin, "alice")
	if _, err := s.Activate(ctx, f, "alice", act.Token); err != nil {
		t.Fatal(err)
	}
	if got := activatedAt(t, admin, "alice"); !got.IsZero() {
		t.Fatalf("without the marker: activated at %v, want none", got)
	}

	s, f, admin = markerSetup(t)
	f.SetSelfMarkerWrite(false)
	act = createPending(t, s, admin, "bob")
	if _, err := s.Activate(ctx, f, "bob", act.Token); err != nil {
		t.Fatal(err)
	}
	if got := activatedAt(t, admin, "bob"); !got.IsZero() {
		t.Fatalf("without write access: activated at %v, want none", got)
	}
}

// A rename copies the entry, and the note of the activation with it.
func TestActivationTimeSurvivesRename(t *testing.T) {
	s, f, admin := markerSetup(t)
	ctx := context.Background()
	act := createPending(t, s, admin, "alice")
	if _, err := s.Activate(ctx, f, "alice", act.Token); err != nil {
		t.Fatal(err)
	}
	want := activatedAt(t, admin, "alice")
	if want.IsZero() {
		t.Fatal("activation was not noted")
	}
	if _, err := s.RenameUser(ctx, admin, "alice", "alicia"); err != nil {
		t.Fatal(err)
	}
	if got := activatedAt(t, admin, "alicia"); !got.Equal(want) {
		t.Fatalf("after the rename: activated at %v, want %v", got, want)
	}
}
