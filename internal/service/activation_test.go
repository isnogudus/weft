package service

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"weft/internal/config"
	"weft/internal/directory"
	"weft/internal/directory/fake"
	"weft/internal/idalloc"
	"weft/internal/password"
)

const testSecret = "test-activation-secret-0123456789abcdef"

// activationSetup returns a service with activation links enabled, the Fake
// behind it (Activate binds through the Directory, not through a Conn) and an
// admin connection. The Fake verifies binds against the stored bcrypt hash and
// lets a user write only their own entry, like ldapd under weft's ACLs.
func activationSetup(t *testing.T) (*Service, *fake.Fake, directory.Conn) {
	t.Helper()
	cfg := config.Default()
	cfg.BaseDN = "dc=example,dc=org"
	cfg.BcryptCost = 4
	cfg.ActivationSecret = testSecret
	f := fake.New("rootpw", idalloc.Range{Min: 10000, Max: 10005}, idalloc.Range{Min: 20000, Max: 20005})
	admin, err := f.BindAdmin(context.Background(), "rootpw")
	if err != nil {
		t.Fatal(err)
	}
	return New(cfg), f, admin
}

func createPending(t *testing.T, s *Service, c directory.Conn, uid string) *Activation {
	t.Helper()
	_, issued, err := s.CreateUser(context.Background(), c, NewUser{UID: uid, CN: uid, SN: uid})
	if err != nil {
		t.Fatal(err)
	}
	if issued.Activation == nil || issued.Password != "" {
		t.Fatalf("expected a pending activation, got %+v", issued)
	}
	return issued.Activation
}

func canBind(f *fake.Fake, uid, pw string) bool {
	c, err := f.BindUser(context.Background(), uid, pw)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

func TestActivationFlow(t *testing.T) {
	s, f, admin := activationSetup(t)
	ctx := context.Background()
	act := createPending(t, s, admin, "alice")

	if want := time.Now().Add(7 * 24 * time.Hour); act.Expires.Sub(want).Abs() > time.Minute {
		t.Fatalf("expires %v, want about %v", act.Expires, want)
	}
	// The whole point: the link's token is not a password.
	if canBind(f, "alice", act.Token) {
		t.Fatal("the raw token must not bind")
	}

	pw, err := s.Activate(ctx, f, "alice", act.Token)
	if err != nil {
		t.Fatal(err)
	}
	if !canBind(f, "alice", pw) {
		t.Fatal("the password returned by Activate must bind")
	}
	if canBind(f, "alice", deriveBindPassword(testSecret, "alice", act.Token)) {
		t.Fatal("the derived bind password must be dead after activation")
	}

	// The link is used up.
	if _, err := s.Activate(ctx, f, "alice", act.Token); !errors.Is(err, ErrActivationInvalid) {
		t.Fatalf("second activation: got %v, want ErrActivationInvalid", err)
	}
	if !canBind(f, "alice", pw) {
		t.Fatal("a failed second activation must leave the password alone")
	}
}

func TestActivateRejects(t *testing.T) {
	s, f, admin := activationSetup(t)
	ctx := context.Background()
	alice := createPending(t, s, admin, "alice")
	bob := createPending(t, s, admin, "bob")

	exp, rnd, _ := strings.Cut(alice.Token, ".")
	later := strconv.FormatInt(alice.Expires.Add(24*time.Hour).Unix(), 10)
	flipped := "A"
	if strings.HasSuffix(rnd, "A") {
		flipped = "B"
	}
	for name, tc := range map[string]struct{ uid, token string }{
		"another user's token":  {"alice", bob.Token},
		"unknown uid":           {"nobody", alice.Token},
		"tampered expiry":       {"alice", later + "." + rnd},
		"tampered random part":  {"alice", exp + "." + rnd[:len(rnd)-1] + flipped},
		"uid in another case":   {"Alice", alice.Token},
		"empty token":           {"alice", ""},
		"no dot":                {"alice", exp + rnd},
		"short random part":     {"alice", exp + "." + rnd[1:]},
		"long random part":      {"alice", exp + "." + rnd + "A"},
		"non-digit expiry":      {"alice", "+" + exp[1:] + "." + rnd},
		"oversized expiry":      {"alice", "9999999999999." + rnd},
		"bad character":         {"alice", exp + "." + rnd[:len(rnd)-1] + "="},
		"extra dot":             {"alice", exp + ".." + rnd[1:]},
		"admin uid":             {"admin", alice.Token},
		"uid with DN separator": {"alice,ou=people", alice.Token},
	} {
		if _, err := s.Activate(ctx, f, tc.uid, tc.token); !errors.Is(err, ErrActivationInvalid) {
			t.Errorf("%s: got %v, want ErrActivationInvalid", name, err)
		}
	}

	// None of that used up the real link.
	if _, err := s.Activate(ctx, f, "alice", alice.Token); err != nil {
		t.Fatalf("the untouched link must still work: %v", err)
	}
}

// unreachableDir fails the test if Activate asks the directory at all.
type unreachableDir struct {
	directory.Directory
	t *testing.T
}

func (d unreachableDir) BindUser(context.Context, string, string) (directory.Conn, error) {
	d.t.Fatal("an expired link must be rejected without a bind")
	return nil, nil
}

func TestActivationExpiry(t *testing.T) {
	s, f, admin := activationSetup(t)
	ctx := context.Background()
	act := createPending(t, s, admin, "alice")

	// At the expiry the link is dead, and the directory is not even asked.
	s.now = func() time.Time { return act.Expires }
	if _, err := s.Activate(ctx, unreachableDir{t: t}, "alice", act.Token); !errors.Is(err, ErrActivationExpired) {
		t.Fatalf("got %v, want ErrActivationExpired", err)
	}
	// Expired or not, the entry's bind password is known to nobody.
	if canBind(f, "alice", act.Token) {
		t.Fatal("the raw token must not bind")
	}

	// One second earlier it still works.
	s.now = func() time.Time { return act.Expires.Add(-time.Second) }
	if _, err := s.Activate(ctx, f, "alice", act.Token); err != nil {
		t.Fatalf("just before the expiry: %v", err)
	}
}

func TestActivationDependsOnSecret(t *testing.T) {
	s, f, admin := activationSetup(t)
	ctx := context.Background()
	act := createPending(t, s, admin, "alice")

	// Rotating the key kills every open link ...
	other := New(s.cfg)
	other.cfg.ActivationSecret = strings.Repeat("x", config.MinActivationSecretLength)
	if _, err := other.Activate(ctx, f, "alice", act.Token); !errors.Is(err, ErrActivationInvalid) {
		t.Fatalf("other key: got %v, want ErrActivationInvalid", err)
	}
	// ... while the original key still redeems it (several instances sharing
	// one key behave alike, and nothing is kept between requests).
	if _, err := New(s.cfg).Activate(ctx, f, "alice", act.Token); err != nil {
		t.Fatalf("same key, fresh service: %v", err)
	}
}

func TestIssueActivationSupersedes(t *testing.T) {
	s, f, admin := activationSetup(t)
	ctx := context.Background()
	if _, _, err := s.CreateUser(ctx, admin, NewUser{UID: "carol", CN: "C", SN: "C", Password: "old-password-1"}); err != nil {
		t.Fatal(err)
	}

	first, err := s.IssueActivation(ctx, admin, "carol")
	if err != nil {
		t.Fatal(err)
	}
	if canBind(f, "carol", "old-password-1") {
		t.Fatal("issuing a link must invalidate the previous password")
	}
	second, err := s.IssueActivation(ctx, admin, "carol")
	if err != nil {
		t.Fatal(err)
	}
	if first.Token == second.Token {
		t.Fatal("every link needs its own token")
	}
	if _, err := s.Activate(ctx, f, "carol", first.Token); !errors.Is(err, ErrActivationInvalid) {
		t.Fatalf("superseded link: got %v, want ErrActivationInvalid", err)
	}
	// "Set password" by the admin kills an open link as well.
	if err := s.SetPassword(ctx, admin, "carol", "chosen-by-admin"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Activate(ctx, f, "carol", second.Token); !errors.Is(err, ErrActivationInvalid) {
		t.Fatalf("link after an admin reset: got %v, want ErrActivationInvalid", err)
	}

	if _, err := s.IssueActivation(ctx, admin, "nobody"); !errors.Is(err, directory.ErrNotFound) {
		t.Fatalf("unknown uid: got %v, want ErrNotFound", err)
	}
	if _, err := s.IssueActivation(ctx, admin, "admin"); err == nil {
		t.Fatal("the admin uid must not get an activation link")
	}
	// Activate would never accept this name, so no link is issued for it.
	f.AddUser(directory.User{UID: "Dave", CN: "D", SN: "D"}, "pw")
	if _, err := s.IssueActivation(ctx, admin, "Dave"); err == nil {
		t.Fatal("a uid Activate cannot accept must not get a link")
	}
}

// Only the admin can issue a link for someone else: for the directory it is a
// password write.
func TestIssueActivationNeedsWriteAccess(t *testing.T) {
	s, f, admin := activationSetup(t)
	ctx := context.Background()
	createPending(t, s, admin, "alice")
	f.AddUser(directory.User{UID: "mallory", CN: "M", SN: "M"}, "pw")
	mallory, err := f.BindUser(ctx, "mallory", "pw")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.IssueActivation(ctx, mallory, "alice"); !errors.Is(err, directory.ErrPermission) {
		t.Fatalf("got %v, want ErrPermission", err)
	}
}

func TestActivationDisabled(t *testing.T) {
	s, c := setup(t) // no activation_secret
	ctx := context.Background()
	f := fake.New("rootpw", idalloc.Range{Min: 1, Max: 2}, idalloc.Range{Min: 1, Max: 2})

	// Without a secret, a user without a password is an error as before.
	if _, _, err := s.CreateUser(ctx, c, NewUser{UID: "erin", CN: "E", SN: "E"}); !errors.Is(err, password.ErrEmpty) {
		t.Fatalf("create without password: got %v, want password.ErrEmpty", err)
	}
	if _, err := s.IssueActivation(ctx, c, "erin"); !errors.Is(err, ErrActivationDisabled) {
		t.Fatalf("issue: got %v, want ErrActivationDisabled", err)
	}
	if _, err := s.Activate(ctx, f, "erin", "1.x"); !errors.Is(err, ErrActivationDisabled) {
		t.Fatalf("activate: got %v, want ErrActivationDisabled", err)
	}
}

func TestCreateUserCredentialModes(t *testing.T) {
	s, f, admin := activationSetup(t)
	ctx := context.Background()

	// A chosen password: nothing is issued, even with activation links on.
	_, issued, err := s.CreateUser(ctx, admin, NewUser{UID: "anna", CN: "A", SN: "A", Password: "chosen-password"})
	if err != nil || issued != (Issued{}) {
		t.Fatalf("chosen password: issued %+v, err %v", issued, err)
	}
	if !canBind(f, "anna", "chosen-password") {
		t.Fatal("chosen password must bind")
	}

	// A generated password comes back once and binds.
	_, issued, err = s.CreateUser(ctx, admin, NewUser{UID: "berta", CN: "B", SN: "B", GeneratePassword: true})
	if err != nil || issued.Activation != nil || issued.Password == "" {
		t.Fatalf("generated password: issued %+v, err %v", issued, err)
	}
	if !canBind(f, "berta", issued.Password) {
		t.Fatal("generated password must bind")
	}

	if _, _, err := s.CreateUser(ctx, admin, NewUser{UID: "clara", CN: "C", SN: "C", Password: "x", GeneratePassword: true}); err == nil {
		t.Fatal("password together with generatePassword must be rejected")
	}
	// A failed create issues nothing and leaves no entry behind.
	_, issued, err = s.CreateUser(ctx, admin, NewUser{UID: "admin", CN: "A", SN: "A"})
	if err == nil || issued != (Issued{}) {
		t.Fatalf("pending admin uid: issued %+v, err %v", issued, err)
	}
	if _, err := admin.GetUser(ctx, "admin"); !errors.Is(err, directory.ErrNotFound) {
		t.Fatalf("no entry expected, got %v", err)
	}
}

func TestDeriveBindPassword(t *testing.T) {
	const token = "1758536400.AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	a := deriveBindPassword(testSecret, "alice", token)
	if a != deriveBindPassword(testSecret, "alice", token) {
		t.Fatal("derivation must be deterministic")
	}
	if len(a) != 43 || len(a) > password.MaxBcryptLength {
		t.Fatalf("derived password has %d characters, want 43", len(a))
	}
	for name, b := range map[string]string{
		"uid":    deriveBindPassword(testSecret, "bob", token),
		"secret": deriveBindPassword(testSecret+"x", "alice", token),
		"token":  deriveBindPassword(testSecret, "alice", "1758536401.AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"),
	} {
		if a == b {
			t.Errorf("derivation ignores the %s", name)
		}
	}
}

func TestActivationTokenRoundTrip(t *testing.T) {
	exp := time.Unix(1758536400, 0)
	token := newActivationToken(exp)
	if len(token) != len("1758536400")+1+activationRandChars {
		t.Fatalf("unexpected token length %d: %q", len(token), token)
	}
	got, err := parseActivationToken(token)
	if err != nil || !got.Equal(exp) {
		t.Fatalf("round trip: got %v, %v", got, err)
	}
	if token == newActivationToken(exp) {
		t.Fatal("two tokens for the same expiry must differ")
	}
}

// The token ends the link, and linkifiers cut trailing punctuation: it must be
// letters and digits only, and use all of them.
func TestActivationTokenAlphabet(t *testing.T) {
	seen := map[rune]bool{}
	for range 200 {
		_, rnd, _ := strings.Cut(newActivationToken(time.Unix(1758536400, 0)), ".")
		for _, r := range rnd {
			if !strings.ContainsRune(activationAlphabet, r) {
				t.Fatalf("token contains %q", r)
			}
			seen[r] = true
		}
	}
	if len(seen) != len(activationAlphabet) {
		t.Errorf("tokens use %d of %d characters", len(seen), len(activationAlphabet))
	}
	for _, token := range []string{
		"1758536400.AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA-",
		"1758536400.AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA_",
		"1758536400.AAAAAAAAAAAAAAAA.AAAAAAAAAAAAAAA",
	} {
		if _, err := parseActivationToken(token); !errors.Is(err, ErrActivationInvalid) {
			t.Errorf("%q: got %v, want ErrActivationInvalid", token, err)
		}
	}
}

// Concurrent requests with the same link: exactly one wins, and the password it
// got is the one in effect.
func TestActivateConcurrently(t *testing.T) {
	s, f, admin := activationSetup(t)
	ctx := context.Background()
	act := createPending(t, s, admin, "alice")

	const n = 8
	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		winners []string
	)
	for range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			pw, err := s.Activate(ctx, f, "alice", act.Token)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				winners = append(winners, pw)
			case !errors.Is(err, ErrActivationInvalid):
				t.Errorf("unexpected error: %v", err)
			}
		}()
	}
	wg.Wait()
	if len(winners) != 1 {
		t.Fatalf("%d activations succeeded, want exactly 1", len(winners))
	}
	if !canBind(f, "alice", winners[0]) {
		t.Fatal("the winning password must be the one in effect")
	}
	if len(s.activating.m) != 0 {
		t.Fatalf("lock table not empty afterwards: %d entries", len(s.activating.m))
	}
}
