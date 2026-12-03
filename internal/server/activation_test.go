package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"weft/internal/config"
	"weft/internal/directory/fake"
	"weft/internal/idalloc"
)

// activationTestServer is a test server with activation links enabled and a
// fast bcrypt cost (every link costs a hash to issue and a bind to redeem).
func activationTestServer(t *testing.T, mutate func(*config.Config)) *httptest.Server {
	t.Helper()
	cfg := config.Default()
	cfg.BaseDN = "dc=example,dc=org"
	cfg.CookieSecure = false
	cfg.BcryptCost = 4
	cfg.ActivationSecret = "test-activation-secret-0123456789abcdef"
	if mutate != nil {
		mutate(&cfg)
	}
	if err := cfg.ValidateActivation(); err != nil {
		t.Fatal(err)
	}
	f := fake.New("rootpw", idalloc.Range{Min: 10000, Max: 10999}, idalloc.Range{Min: 20000, Max: 20999})
	return testServerFake(t, cfg, f)
}

// createPending creates a user without a password and returns the token of
// the activation link issued for it.
func createPending(t *testing.T, admin *client, uid string) activationDTO {
	t.Helper()
	resp, b := admin.do(http.MethodPost, "/api/users", createUserReq{UID: uid, CN: uid, SN: uid})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create %s: %d %s", uid, resp.StatusCode, b)
	}
	var out createdUserDTO
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	if out.UID != uid || out.Activation == nil || out.Activation.Token == "" || out.Password != "" {
		t.Fatalf("create %s: expected a user with an activation, got %s", uid, b)
	}
	return *out.Activation
}

// activate redeems a link the way the activation page does: no session, no
// CSRF token.
func activate(t *testing.T, ts *httptest.Server, uid, token string) (*http.Response, activatedDTO, string) {
	t.Helper()
	resp, b := newClient(t, ts.URL).do(http.MethodPost, "/api/activate", activateReq{UID: uid, Token: token})
	var ok activatedDTO
	var fail errorResponse
	_ = json.Unmarshal(b, &ok)
	_ = json.Unmarshal(b, &fail)
	return resp, ok, fail.Error
}

var generatedPassword = regexp.MustCompile(`^[a-km-np-x0-9]{4}\.[a-km-np-x0-9]{4}\.[a-km-np-x0-9]{4}$`)

func TestActivationLinkFlow(t *testing.T) {
	ts := activationTestServer(t, nil)
	admin := adminClient(t, ts)
	act := createPending(t, admin, "alice")

	if want := time.Now().Add(7 * 24 * time.Hour); act.Expires.Sub(want).Abs() > time.Minute {
		t.Fatalf("expires %v, want about %v", act.Expires, want)
	}

	// The link is not a password: the token logs in nowhere.
	if code := newClient(t, ts.URL).login("alice", act.Token); code != http.StatusUnauthorized {
		t.Fatalf("login with the raw token: %d, want 401", code)
	}

	resp, got, _ := activate(t, ts, "alice", act.Token)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("activate: %d", resp.StatusCode)
	}
	if got.UID != "alice" || !generatedPassword.MatchString(got.Password) {
		t.Fatalf("activate answered %+v", got)
	}
	if cc := resp.Header.Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", cc)
	}

	alice := newClient(t, ts.URL)
	if code := alice.login("alice", got.Password); code != http.StatusOK {
		t.Fatalf("login with the activated password: %d", code)
	}
	// The password is hers to change in the self-service afterwards.
	if resp, b := alice.do(http.MethodPost, "/api/me/password", passwordReq{OldPassword: got.Password, NewPassword: "chosen-by-alice-1"}); resp.StatusCode != http.StatusOK {
		t.Fatalf("change password after activation: %d %s", resp.StatusCode, b)
	}

	// The link is used up, and says so without confirming that alice exists.
	resp, _, msg := activate(t, ts, "alice", act.Token)
	if resp.StatusCode != http.StatusUnauthorized || msg != activationInvalidMsg {
		t.Fatalf("second activation: %d %q", resp.StatusCode, msg)
	}
	resp, _, msgUnknown := activate(t, ts, "nobody", act.Token)
	if resp.StatusCode != http.StatusUnauthorized || msgUnknown != msg {
		t.Fatalf("unknown uid must answer like a used link: %d %q", resp.StatusCode, msgUnknown)
	}
}

func TestActivationIgnoresSession(t *testing.T) {
	ts := activationTestServer(t, nil)
	admin := adminClient(t, ts)
	act := createPending(t, admin, "alice")

	// Redeemed from a browser that happens to hold an admin session, with a
	// wrong CSRF token: neither matters, and the admin stays logged in.
	admin.csrf = "bogus"
	resp, b := admin.do(http.MethodPost, "/api/activate", activateReq{UID: "alice", Token: act.Token})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("activate inside an admin session: %d %s", resp.StatusCode, b)
	}
	if resp, _ := admin.do(http.MethodGet, "/api/users", nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("admin session after activation: %d", resp.StatusCode)
	}
}

func TestActivationExpired(t *testing.T) {
	// A TTL below the token's one-second resolution expires at once.
	ts := activationTestServer(t, func(c *config.Config) { c.ActivationLinkTTL = config.Duration(time.Nanosecond) })
	admin := adminClient(t, ts)
	act := createPending(t, admin, "alice")

	resp, _, msg := activate(t, ts, "alice", act.Token)
	if resp.StatusCode != http.StatusGone || msg != activationExpiredMsg {
		t.Fatalf("expired link: %d %q, want 410", resp.StatusCode, msg)
	}
	// Expired, and still not a password.
	if code := newClient(t, ts.URL).login("alice", act.Token); code != http.StatusUnauthorized {
		t.Fatalf("login with an expired token: %d, want 401", code)
	}
}

func TestActivationMalformedRequests(t *testing.T) {
	for name, uid := range map[string]string{
		"empty request":   "",
		"no token":        "alice",
		"garbage token":   "alice",
		"token as uid":    "token",
		"dn injection":    "alice,ou=people,dc=example,dc=org",
		"the admin's uid": "admin",
	} {
		t.Run(name, func(t *testing.T) {
			// A server per case: they would otherwise share one rate-limit bucket.
			ts := activationTestServer(t, nil)
			act := createPending(t, adminClient(t, ts), "alice")
			token := act.Token
			switch name {
			case "empty request", "no token":
				token = ""
			case "garbage token":
				token = "not-a-token"
			case "token as uid":
				uid = act.Token
			}
			resp, _, msg := activate(t, ts, uid, token)
			if resp.StatusCode != http.StatusUnauthorized || msg != activationInvalidMsg {
				t.Fatalf("%d %q, want 401", resp.StatusCode, msg)
			}
			// The real link survived the attempt.
			if resp, _, _ := activate(t, ts, "alice", act.Token); resp.StatusCode != http.StatusOK {
				t.Fatalf("valid link afterwards: %d", resp.StatusCode)
			}
		})
	}
}

// A body that is not the expected JSON is a 400, not a link verdict.
func TestActivationBadBody(t *testing.T) {
	ts := activationTestServer(t, nil)
	resp, _ := newClient(t, ts.URL).do(http.MethodPost, "/api/activate", map[string]string{"uid": "alice", "password": "x"})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("unknown field: %d, want 400", resp.StatusCode)
	}
}

// A directory without the rule that lets users write their own userPassword
// accepts the link's bind and refuses the write. That is not the link's fault:
// the answer says so, and the link still works once the rule is in place.
func TestActivationRefusedByTheDirectory(t *testing.T) {
	cfg := config.Default()
	cfg.BaseDN = "dc=example,dc=org"
	cfg.CookieSecure = false
	cfg.BcryptCost = 4
	cfg.ActivationSecret = "test-activation-secret-0123456789abcdef"
	f := fake.New("rootpw", idalloc.Range{Min: 10000, Max: 10999}, idalloc.Range{Min: 20000, Max: 20999})
	f.SetSelfPasswordWrite(false)
	ts := testServerFake(t, cfg, f)
	admin := adminClient(t, ts)
	act := createPending(t, admin, "alice")

	resp, _, msg := activate(t, ts, "alice", act.Token)
	if resp.StatusCode != http.StatusForbidden || msg != activationRefusedMsg {
		t.Fatalf("refused write: %d %q", resp.StatusCode, msg)
	}

	f.SetSelfPasswordWrite(true)
	resp, out, _ := activate(t, ts, "alice", act.Token)
	if resp.StatusCode != http.StatusOK || out.Password == "" {
		t.Fatalf("same link after the rule was added: %d", resp.StatusCode)
	}
}

func TestActivationRateLimit(t *testing.T) {
	ts := activationTestServer(t, nil)
	admin := adminClient(t, ts)
	act := createPending(t, admin, "alice")

	for i := range 5 {
		if resp, _, _ := activate(t, ts, "alice", "1."+strings.Repeat("A", 32)); resp.StatusCode != http.StatusUnauthorized && resp.StatusCode != http.StatusGone {
			t.Fatalf("attempt %d: %d", i, resp.StatusCode)
		}
	}
	// The sixth attempt within the window is refused -- even the valid link.
	if resp, _, _ := activate(t, ts, "alice", act.Token); resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("expected 429, got %d", resp.StatusCode)
	}
	// Activation attempts do not eat into the login quota.
	if code := newClient(t, ts.URL).login("admin", "rootpw"); code != http.StatusOK {
		t.Fatalf("login after exhausting the activation limit: %d", code)
	}
}

func TestActivationSuccessResetsRateLimit(t *testing.T) {
	ts := activationTestServer(t, nil)
	admin := adminClient(t, ts)

	// A whole office behind one address activating in the same minute must
	// not lock itself out.
	for _, uid := range []string{"u1", "u2", "u3", "u4", "u5", "u6", "u7"} {
		act := createPending(t, admin, uid)
		if resp, _, msg := activate(t, ts, uid, act.Token); resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: %d %q", uid, resp.StatusCode, msg)
		}
	}
}

func TestReissueActivation(t *testing.T) {
	ts := activationTestServer(t, nil)
	admin := adminClient(t, ts)
	admin.do(http.MethodPost, "/api/users", createUserReq{UID: "bob", CN: "Bob", SN: "B", Password: "forgotten-password"})

	resp, b := admin.do(http.MethodPost, "/api/users/bob/activation", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("reissue: %d %s", resp.StatusCode, b)
	}
	if cc := resp.Header.Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", cc)
	}
	var first activationDTO
	_ = json.Unmarshal(b, &first)
	if first.Token == "" || first.Expires.IsZero() {
		t.Fatalf("reissue answered %s", b)
	}
	// The previous password is gone with the call ...
	if code := newClient(t, ts.URL).login("bob", "forgotten-password"); code != http.StatusUnauthorized {
		t.Fatalf("old password after reissue: %d, want 401", code)
	}
	// ... and so is a previous link once a newer one exists.
	_, b = admin.do(http.MethodPost, "/api/users/bob/activation", nil)
	var second activationDTO
	_ = json.Unmarshal(b, &second)
	if resp, _, _ := activate(t, ts, "bob", first.Token); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("superseded link: %d, want 401", resp.StatusCode)
	}
	resp, got, _ := activate(t, ts, "bob", second.Token)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("current link: %d", resp.StatusCode)
	}
	if code := newClient(t, ts.URL).login("bob", got.Password); code != http.StatusOK {
		t.Fatalf("login after reactivation: %d", code)
	}

	// An admin setting a password kills an open link.
	_, b = admin.do(http.MethodPost, "/api/users/bob/activation", nil)
	var third activationDTO
	_ = json.Unmarshal(b, &third)
	admin.do(http.MethodPost, "/api/users/bob/password", passwordReq{NewPassword: "set-by-the-admin"})
	if resp, _, _ := activate(t, ts, "bob", third.Token); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("link after an admin reset: %d, want 401", resp.StatusCode)
	}

	if resp, _ := admin.do(http.MethodPost, "/api/users/nobody/activation", nil); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("reissue for an unknown uid: %d, want 404", resp.StatusCode)
	}
	if resp, _ := admin.do(http.MethodPost, "/api/users/admin/activation", nil); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("reissue for the admin uid: %d, want 400", resp.StatusCode)
	}
}

func TestActivationAdminEndpointsNeedAdmin(t *testing.T) {
	ts := activationTestServer(t, nil)
	admin := adminClient(t, ts)
	admin.do(http.MethodPost, "/api/users", createUserReq{UID: "bob", CN: "Bob", SN: "B", Password: "longpassword12"})
	admin.do(http.MethodPost, "/api/users", createUserReq{UID: "carol", CN: "Carol", SN: "C", Password: "longpassword12"})

	anon := newClient(t, ts.URL)
	bob := newClient(t, ts.URL)
	if code := bob.login("bob", "longpassword12"); code != http.StatusOK {
		t.Fatalf("bob login: %d", code)
	}
	for _, tc := range []struct{ method, path string }{
		{http.MethodPost, "/api/users/carol/activation"},
		{http.MethodPost, "/api/users/bob/activation"}, // not even for oneself
		{http.MethodGet, "/api/password/suggest"},
	} {
		if resp, _ := anon.do(tc.method, tc.path, nil); resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("anonymous %s %s: %d, want 401", tc.method, tc.path, resp.StatusCode)
		}
		if resp, _ := bob.do(tc.method, tc.path, nil); resp.StatusCode != http.StatusForbidden {
			t.Errorf("non-admin %s %s: %d, want 403", tc.method, tc.path, resp.StatusCode)
		}
	}
	// Nothing happened to either password.
	if code := newClient(t, ts.URL).login("carol", "longpassword12"); code != http.StatusOK {
		t.Fatalf("carol login: %d", code)
	}
}

func TestActivationDisabled(t *testing.T) {
	ts := testServer(t) // no activation_secret
	admin := adminClient(t, ts)

	// Creating a user requires a password, as it always did.
	if resp, b := admin.do(http.MethodPost, "/api/users", createUserReq{UID: "alice", CN: "A", SN: "A"}); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("create without password: %d %s, want 400", resp.StatusCode, b)
	}
	admin.do(http.MethodPost, "/api/users", createUserReq{UID: "bob", CN: "Bob", SN: "B", Password: "longpassword12"})

	resp, _, msg := activate(t, ts, "bob", "1."+strings.Repeat("A", 32))
	if resp.StatusCode != http.StatusNotFound || msg != activationDisabledMsg {
		t.Fatalf("activate: %d %q, want 404", resp.StatusCode, msg)
	}
	if resp, _ := admin.do(http.MethodPost, "/api/users/bob/activation", nil); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("reissue: %d, want 404", resp.StatusCode)
	}
	if code := newClient(t, ts.URL).login("bob", "longpassword12"); code != http.StatusOK {
		t.Fatalf("bob's password must be untouched: %d", code)
	}

	_, b := admin.do(http.MethodGet, "/api/meta", nil)
	var meta metaDTO
	_ = json.Unmarshal(b, &meta)
	if meta.ActivationEnabled {
		t.Fatal("meta must report activation as disabled")
	}
	// Generated passwords do not depend on the feature.
	resp, b = admin.do(http.MethodPost, "/api/users", createUserReq{UID: "carol", CN: "C", SN: "C", GeneratePassword: true})
	var created createdUserDTO
	_ = json.Unmarshal(b, &created)
	if resp.StatusCode != http.StatusCreated || !generatedPassword.MatchString(created.Password) || created.Activation != nil {
		t.Fatalf("create with generatePassword: %d %s", resp.StatusCode, b)
	}
	if code := newClient(t, ts.URL).login("carol", created.Password); code != http.StatusOK {
		t.Fatalf("login with the generated password: %d", code)
	}
}

func TestMetaExposesActivation(t *testing.T) {
	ts := activationTestServer(t, func(c *config.Config) { c.ActivationLinkTTL = config.Duration(48 * time.Hour) })
	admin := adminClient(t, ts)
	_, b := admin.do(http.MethodGet, "/api/meta", nil)
	var meta metaDTO
	if err := json.Unmarshal(b, &meta); err != nil {
		t.Fatal(err)
	}
	if !meta.ActivationEnabled || meta.ActivationLinkTTLSeconds != 48*3600 {
		t.Fatalf("meta: enabled=%v ttl=%d", meta.ActivationEnabled, meta.ActivationLinkTTLSeconds)
	}
	// The secret itself is nobody's business.
	if strings.Contains(string(b), "test-activation-secret") {
		t.Fatal("meta leaks the activation secret")
	}
}

func TestSuggestPassword(t *testing.T) {
	ts := testServer(t)
	admin := adminClient(t, ts)
	seen := map[string]bool{}
	for range 3 {
		resp, b := admin.do(http.MethodGet, "/api/password/suggest", nil)
		var out suggestedPasswordDTO
		_ = json.Unmarshal(b, &out)
		if resp.StatusCode != http.StatusOK || !generatedPassword.MatchString(out.Password) {
			t.Fatalf("suggest: %d %s", resp.StatusCode, b)
		}
		if cc := resp.Header.Get("Cache-Control"); cc != "no-store" {
			t.Fatalf("Cache-Control = %q, want no-store", cc)
		}
		seen[out.Password] = true
	}
	if len(seen) != 3 {
		t.Fatalf("suggestions repeat: %v", seen)
	}
}

func TestImportIssuesCredentials(t *testing.T) {
	ts := activationTestServer(t, nil)
	admin := adminClient(t, ts)

	rows := []importRowReq{
		row(0, "anna"), // brings its own password
		{Row: 1, createUserReq: createUserReq{UID: "berta", CN: "B", SN: "B"}},
		{Row: 2, createUserReq: createUserReq{UID: "clara", CN: "C", SN: "C", GeneratePassword: true}},
		{Row: 3, createUserReq: createUserReq{UID: "dora", CN: "D", SN: "D", Password: "x", GeneratePassword: true}},
	}
	code, res := postImport(t, admin, rows)
	if code != http.StatusOK {
		t.Fatalf("import: %d", code)
	}
	wantStatuses(t, res, "created", "created", "created", "invalid")

	anna, berta, clara := res.Results[0], res.Results[1], res.Results[2]
	if anna.Activation != nil || anna.Password != "" {
		t.Fatalf("a row with its own password gets nothing issued: %+v", anna)
	}
	if berta.Activation == nil || berta.Password != "" {
		t.Fatalf("a row without a password gets a link: %+v", berta)
	}
	if clara.Activation != nil || !generatedPassword.MatchString(clara.Password) {
		t.Fatalf("a generatePassword row gets a password: %+v", clara)
	}

	if code := newClient(t, ts.URL).login("clara", clara.Password); code != http.StatusOK {
		t.Fatalf("login with the generated password: %d", code)
	}
	resp, got, _ := activate(t, ts, "berta", berta.Activation.Token)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("activate imported user: %d", resp.StatusCode)
	}
	if code := newClient(t, ts.URL).login("berta", got.Password); code != http.StatusOK {
		t.Fatalf("login after activation: %d", code)
	}
}
