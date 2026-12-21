package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"weft/internal/config"
	"weft/internal/directory"
	"weft/internal/directory/fake"
	"weft/internal/idalloc"
)

// markerTestServer is activationTestServer with pending activations marked in
// the directory (activation marker attribute).
func markerTestServer(t *testing.T, mutate func(*config.Config)) *httptest.Server {
	t.Helper()
	cfg := config.Default()
	cfg.BaseDN = "dc=example,dc=org"
	cfg.BcryptCost = 4
	cfg.ActivationSecret = "test-activation-secret-0123456789abcdef"
	cfg.ActivationMarkerAttr = "businessCategory"
	if mutate != nil {
		mutate(&cfg)
	}
	if err := cfg.ValidateActivation(); err != nil {
		t.Fatal(err)
	}
	f := fake.New("rootpw", idalloc.Range{Min: 10000, Max: 10999}, idalloc.Range{Min: 20000, Max: 20999})
	f.SetActivationMarker(cfg.ActivationMarkerEnabled())
	return testServerFake(t, cfg, f)
}

func listUsers(t *testing.T, c *client, query string) userListDTO {
	t.Helper()
	resp, b := c.do(http.MethodGet, "/api/users"+query, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list users%s: %d %s", query, resp.StatusCode, b)
	}
	var out userListDTO
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func getUser(t *testing.T, c *client, uid string) userDTO {
	t.Helper()
	resp, b := c.do(http.MethodGet, "/api/users/"+uid, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get %s: %d %s", uid, resp.StatusCode, b)
	}
	var out userDTO
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func pendingByUID(l userListDTO) map[string]*pendingActivationDTO {
	out := map[string]*pendingActivationDTO{}
	for _, u := range l.Users {
		out[u.UID] = u.PendingActivation
	}
	return out
}

func TestPendingActivationsAreListed(t *testing.T) {
	ts := markerTestServer(t, nil)
	admin := adminClient(t, ts)

	_, b := admin.do(http.MethodGet, "/api/meta", nil)
	var meta metaDTO
	_ = json.Unmarshal(b, &meta)
	if !meta.ActivationMarker {
		t.Fatal("meta must announce the marker")
	}

	// The answer to the create already says the user is pending.
	resp, b := admin.do(http.MethodPost, "/api/users", createUserReq{UID: "alice", CN: "alice", SN: "alice"})
	var created createdUserDTO
	_ = json.Unmarshal(b, &created)
	if resp.StatusCode != http.StatusCreated || created.Activation == nil || created.PendingActivation == nil {
		t.Fatalf("create: %d %s", resp.StatusCode, b)
	}
	if !created.PendingActivation.Expires.Equal(created.Activation.Expires) || created.PendingActivation.Expired {
		t.Fatalf("create: pending %+v, link expires %v", created.PendingActivation, created.Activation.Expires)
	}
	act := *created.Activation
	if resp, b := admin.do(http.MethodPost, "/api/users", createUserReq{UID: "bob", CN: "bob", SN: "bob", Password: "bobs-password"}); resp.StatusCode != http.StatusCreated {
		t.Fatalf("create bob: %d %s", resp.StatusCode, b)
	}

	all := listUsers(t, admin, "")
	pending := pendingByUID(all)
	if all.Total != 2 || pending["alice"] == nil || pending["bob"] != nil {
		t.Fatalf("list: total=%d alice=%+v bob=%+v", all.Total, pending["alice"], pending["bob"])
	}
	only := listUsers(t, admin, "?pending=1")
	if only.Total != 1 || len(only.Users) != 1 || only.Users[0].UID != "alice" {
		t.Fatalf("pending filter: %+v", only)
	}
	// The filter combines with the search term.
	if got := listUsers(t, admin, "?pending=1&q=bob"); got.Total != 0 {
		t.Fatalf("pending filter with a term for an activated user: %+v", got)
	}
	if got := getUser(t, admin, "alice"); got.PendingActivation == nil {
		t.Fatal("the user's details must show the pending activation")
	}

	if resp, _, _ := activate(t, ts, "alice", act.Token); resp.StatusCode != http.StatusOK {
		t.Fatalf("activate: %d", resp.StatusCode)
	}
	if got := listUsers(t, admin, "?pending=1"); got.Total != 0 {
		t.Fatalf("after activation nobody is pending: %+v", got)
	}
	if got := getUser(t, admin, "alice"); got.PendingActivation != nil {
		t.Fatalf("alice is activated, got %+v", got.PendingActivation)
	}
}

func TestExpiredActivationIsListedAsExpired(t *testing.T) {
	ts := markerTestServer(t, func(c *config.Config) { c.ActivationLinkTTL = config.Duration(time.Nanosecond) })
	admin := adminClient(t, ts)
	createPending(t, admin, "alice")

	only := listUsers(t, admin, "?pending=1")
	if only.Total != 1 || only.Users[0].PendingActivation == nil || !only.Users[0].PendingActivation.Expired {
		t.Fatalf("an expired link must still be listed, as expired: %+v", only)
	}
}

// Setting a password and issuing a new link both go through the admin; the
// marker has to follow either.
func TestPendingActivationFollowsAdminActions(t *testing.T) {
	ts := markerTestServer(t, nil)
	admin := adminClient(t, ts)
	first := createPending(t, admin, "alice")

	if resp, b := admin.do(http.MethodPost, "/api/users/alice/password", passwordReq{NewPassword: "set-by-the-admin"}); resp.StatusCode != http.StatusOK {
		t.Fatalf("reset password: %d %s", resp.StatusCode, b)
	}
	if got := getUser(t, admin, "alice"); got.PendingActivation != nil {
		t.Fatalf("a password ends the pending state, got %+v", got.PendingActivation)
	}
	if resp, _, _ := activate(t, ts, "alice", first.Token); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("the old link must be dead: %d", resp.StatusCode)
	}

	resp, b := admin.do(http.MethodPost, "/api/users/alice/activation", nil)
	var second activationDTO
	_ = json.Unmarshal(b, &second)
	if resp.StatusCode != http.StatusOK || second.Token == "" {
		t.Fatalf("issue activation: %d %s", resp.StatusCode, b)
	}
	got := getUser(t, admin, "alice")
	if got.PendingActivation == nil || !got.PendingActivation.Expires.Equal(second.Expires) {
		t.Fatalf("pending %+v, link expires %v", got.PendingActivation, second.Expires)
	}
}

func TestNoPendingActivationsWithoutMarker(t *testing.T) {
	ts := activationTestServer(t, nil)
	admin := adminClient(t, ts)
	createPending(t, admin, "alice")

	_, b := admin.do(http.MethodGet, "/api/meta", nil)
	var meta metaDTO
	_ = json.Unmarshal(b, &meta)
	if meta.ActivationMarker {
		t.Fatal("meta must not announce a marker that is not configured")
	}
	if got := getUser(t, admin, "alice"); got.PendingActivation != nil {
		t.Fatalf("nothing is known without the marker, got %+v", got.PendingActivation)
	}
	if got := listUsers(t, admin, "?pending=1"); got.Total != 0 {
		t.Fatalf("nobody is known to be pending without the marker: %+v", got)
	}
}

func TestRenameReissuesActivationLink(t *testing.T) {
	ts := markerTestServer(t, nil)
	admin := adminClient(t, ts)
	old := createPending(t, admin, "alice")

	resp, b := admin.do(http.MethodPost, "/api/users/alice/rename", map[string]string{"newUid": "alicia"})
	var out renamedUserDTO
	_ = json.Unmarshal(b, &out)
	if resp.StatusCode != http.StatusOK || !out.OK || out.Activation == nil || out.ActivationLost {
		t.Fatalf("rename: %d %s", resp.StatusCode, b)
	}
	if out.Activation.Token == old.Token {
		t.Fatal("the rename must issue a new token")
	}
	if cc := resp.Header.Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", cc)
	}
	if resp, _, _ := activate(t, ts, "alicia", old.Token); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("old link under the new uid: %d, want 401", resp.StatusCode)
	}
	resp, got, _ := activate(t, ts, "alicia", out.Activation.Token)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("activate with the new link: %d", resp.StatusCode)
	}
	if code := newClient(t, ts.URL).login("alicia", got.Password); code != http.StatusOK {
		t.Fatalf("login after activation: %d", code)
	}

	// An activated user is simply renamed.
	resp, b = admin.do(http.MethodPost, "/api/users/alicia/rename", map[string]string{"newUid": "alice"})
	out = renamedUserDTO{}
	_ = json.Unmarshal(b, &out)
	if resp.StatusCode != http.StatusOK || !out.OK || out.Activation != nil || out.ActivationLost {
		t.Fatalf("rename of an activated user: %d %s", resp.StatusCode, b)
	}
	if code := newClient(t, ts.URL).login("alice", got.Password); code != http.StatusOK {
		t.Fatalf("login after the second rename: %d", code)
	}
}

func TestRenameThatLosesTheLink(t *testing.T) {
	ts, f := markerFake(t)
	admin := adminClient(t, ts)
	createPending(t, admin, "alice")
	createPending(t, admin, "bob")

	// The directory takes the rename and refuses the link that should
	// replace the one it invalidated.
	f.SetActivationFault(func(string) error { return errors.New("directory went away") })
	resp, b := admin.do(http.MethodPost, "/api/users/alice/rename", map[string]string{"newUid": "alicia"})
	var out renamedUserDTO
	_ = json.Unmarshal(b, &out)
	if resp.StatusCode != http.StatusOK || !out.OK || out.Activation != nil || !out.ActivationLost {
		t.Fatalf("rename without a new link: %d %s", resp.StatusCode, b)
	}
	f.SetActivationFault(nil)

	// Errors of the rename itself are still errors.
	if resp, _ := admin.do(http.MethodPost, "/api/users/nobody/rename", map[string]string{"newUid": "somebody"}); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("rename of an unknown user: %d, want 404", resp.StatusCode)
	}
	if resp, _ := admin.do(http.MethodPost, "/api/users/bob/rename", map[string]string{"newUid": "alicia"}); resp.StatusCode != http.StatusConflict {
		t.Fatalf("rename onto an existing uid: %d, want 409", resp.StatusCode)
	}
}

// The API refuses what the UI does not offer: renaming the admin's own entry,
// and renaming another user onto the admin uid.
func TestRenameSparesTheAdmin(t *testing.T) {
	ts := markerTestServer(t, nil)
	admin := adminClient(t, ts)
	createPending(t, admin, "alice")

	resp, b := admin.do(http.MethodPost, "/api/users/alice/rename", map[string]string{"newUid": "admin"})
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("rename onto the admin uid: %d %s, want 409", resp.StatusCode, b)
	}
	if got := getUser(t, admin, "alice"); got.UID != "alice" {
		t.Fatalf("alice must be untouched: %+v", got)
	}
	resp, b = admin.do(http.MethodPost, "/api/users/admin/rename", map[string]string{"newUid": "boss"})
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("rename of the admin entry: %d %s, want 403", resp.StatusCode, b)
	}
	if resp, _ := admin.do(http.MethodGet, "/api/users/boss", nil); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("no entry may appear under the new name: %d", resp.StatusCode)
	}
}

// markerFake returns a server over a Fake the test can reach into, with
// pending activations marked.
func markerFake(t *testing.T) (*httptest.Server, *fake.Fake) {
	t.Helper()
	cfg := config.Default()
	cfg.BcryptCost = 4
	cfg.ActivationSecret = "test-activation-secret-0123456789abcdef"
	cfg.ActivationMarkerAttr = "businessCategory"
	f := fake.New("rootpw", idalloc.Range{Min: 10000, Max: 10999}, idalloc.Range{Min: 20000, Max: 20999})
	f.SetActivationMarker(true)
	return testServerFake(t, cfg, f), f
}

func TestExpiredFilterAndCounts(t *testing.T) {
	ts, f := markerFake(t)
	admin := adminClient(t, ts)
	// alice's link has run out, bob's has not, carol has a password.
	f.AddUser(directory.User{UID: "alice", CN: "alice", SN: "alice", ActivationExpires: time.Now().Add(-time.Hour)}, "pw")
	f.AddUser(directory.User{UID: "bob", CN: "bob", SN: "bob", ActivationExpires: time.Now().Add(time.Hour)}, "pw")
	f.AddUser(directory.User{UID: "carol", CN: "carol", SN: "carol"}, "pw")

	all := listUsers(t, admin, "")
	if all.Total != 3 || all.Counts.Pending != 2 || all.Counts.Expired != 1 || all.Counts.Locked != 0 {
		t.Fatalf("total %d, counts %+v, want 3 users, 2 pending, 1 expired", all.Total, all.Counts)
	}
	exp := listUsers(t, admin, "?pending=expired")
	if exp.Total != 1 || len(exp.Users) != 1 || exp.Users[0].UID != "alice" {
		t.Fatalf("pending=expired: %+v", exp)
	}
	// The counts describe the search, not the status filter.
	if exp.Counts != all.Counts {
		t.Fatalf("counts under the filter = %+v, want %+v", exp.Counts, all.Counts)
	}
	if got := listUsers(t, admin, "?q=bob"); got.Counts.Pending != 1 || got.Counts.Expired != 0 {
		t.Fatalf("counts for q=bob = %+v", got.Counts)
	}
}

// The API says when a user redeemed their link, and stops saying it once a
// new link is issued.
func TestActivatedAtIsReported(t *testing.T) {
	ts := markerTestServer(t, nil)
	admin := adminClient(t, ts)
	act := createPending(t, admin, "alice")
	if got := getUser(t, admin, "alice"); got.ActivatedAt != nil {
		t.Fatalf("pending user: activatedAt = %v", got.ActivatedAt)
	}

	before := time.Now().Add(-2 * time.Second)
	if resp, _, _ := activate(t, ts, "alice", act.Token); resp.StatusCode != http.StatusOK {
		t.Fatalf("activate: %d", resp.StatusCode)
	}
	got := getUser(t, admin, "alice")
	if got.ActivatedAt == nil || got.ActivatedAt.Before(before) || got.ActivatedAt.After(time.Now().Add(2*time.Second)) {
		t.Fatalf("activatedAt = %v, want about now", got.ActivatedAt)
	}
	if got.PendingActivation != nil {
		t.Fatalf("still pending after activation: %+v", got.PendingActivation)
	}
	// The list carries it too.
	if l := listUsers(t, admin, ""); len(l.Users) != 1 || l.Users[0].ActivatedAt == nil {
		t.Fatalf("list: %+v", l.Users)
	}

	if resp, b := admin.do(http.MethodPost, "/api/users/alice/activation", nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("issue activation: %d %s", resp.StatusCode, b)
	}
	if got := getUser(t, admin, "alice"); got.ActivatedAt != nil || got.PendingActivation == nil {
		t.Fatalf("after a new link: %+v", got)
	}
}
