package service

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"weft/internal/directory"
	"weft/internal/password"
)

// Activation links let an admin create a user without ever knowing a password
// for them. weft keeps no state for this and has no service account; the
// directory is the only store:
//
//	token        = <exp> "." <rand>      exp: Unix seconds, rand: 32 random letters and digits
//	bindpw       = base64url(HMAC-SHA256(activation secret, uid "." token))
//	userPassword = {CRYPT} bcrypt(bindpw)
//
// The link carries the token only. Whoever holds it cannot bind anywhere --
// not to weft, not to any other service using the directory -- because the
// entry's one bind password is derived with a key only weft has. Activate
// derives it, binds *as the user*, and replaces userPassword with the hash of a
// fresh password over the "by self" write access weft requires anyway. After
// that the derived value no longer binds, so the link is used up. bindpw never
// leaves the process and is never logged.
//
// The expiry is part of the token and therefore of the derivation: changing it
// in the link changes bindpw, and the bind fails. Past the expiry weft refuses
// to derive, and nobody else can.

var (
	// ErrActivationDisabled is returned when no activation secret is configured.
	ErrActivationDisabled = errors.New("activation links are disabled")
	// ErrActivationInvalid covers everything that makes a link unusable short
	// of expiry -- malformed, tampered with, already redeemed, superseded,
	// unknown uid -- so the answer says nothing about which users exist.
	ErrActivationInvalid = errors.New("activation link is invalid or already used")
	// ErrActivationExpired is returned for a well-formed link past its expiry.
	// It is decided from the token alone, without asking the directory.
	ErrActivationExpired = errors.New("activation link has expired")
	// ErrAdminEntry is returned when an operation that would shut the admin
	// out -- renaming or locking -- is asked for the admin's own entry.
	ErrAdminEntry = errors.New("the admin account cannot be renamed or locked")
	// ErrAdminUIDTaken is returned by RenameUser when the new name is the
	// admin uid.
	ErrAdminUIDTaken = errors.New("the admin uid cannot be given to another user")
	// ErrRenamedWithoutLink is returned by RenameUser when the rename went
	// through but the activation link it invalidated could not be replaced.
	ErrRenamedWithoutLink = errors.New("user was renamed, but no new activation link could be issued")
)

const (
	activationRandChars = 32 // 62^32, about 190 bits
	activationExpDigits = 12 // Unix seconds stay below 10^12 for 30,000 years

	// activationAlphabet is letters and digits only, on purpose. The token is
	// the end of the link, and the programs a link travels through -- mail
	// clients, messengers, Markdown renderers -- decide by themselves where a
	// URL in running text stops. Many of them cut trailing punctuation, some
	// including "_" and "-", so a base64url token would arrive one character
	// short every so often. No linkifier cuts a letter or a digit.
	activationAlphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
)

// Activation is a freshly issued link: the token to put into it and the moment
// it stops being redeemable.
type Activation struct {
	Token   string
	Expires time.Time
}

// Issued reports what CreateUser came up with when the caller supplied no
// password. At most one field is set; both are empty when the caller chose the
// password.
type Issued struct {
	// Activation is set when the user was created pending activation.
	Activation *Activation
	// Password is the generated plaintext password (NewUser.GeneratePassword).
	Password string
}

// newActivationToken builds the token for a link expiring at exp.
func newActivationToken(exp time.Time) string {
	// Bytes at or above the largest multiple of the alphabet size are thrown
	// away, so every character is equally likely.
	const limit = 256 - 256%len(activationAlphabet)
	out := make([]byte, 0, activationRandChars)
	var buf [activationRandChars]byte
	for len(out) < activationRandChars {
		// crypto/rand.Read never returns an error (it aborts the program if
		// the system's randomness source fails).
		_, _ = rand.Read(buf[:])
		for _, b := range buf {
			if int(b) < limit && len(out) < activationRandChars {
				out = append(out, activationAlphabet[int(b)%len(activationAlphabet)])
			}
		}
	}
	return strconv.FormatInt(exp.Unix(), 10) + "." + string(out)
}

// parseActivationToken checks the token's shape and returns its expiry. The
// grammar is strict -- digits, one dot, exactly 32 letters and digits -- so
// a token has one spelling and uid "." token splits one way only.
func parseActivationToken(token string) (time.Time, error) {
	expStr, randStr, ok := strings.Cut(token, ".")
	if !ok || expStr == "" || len(expStr) > activationExpDigits || len(randStr) != activationRandChars {
		return time.Time{}, ErrActivationInvalid
	}
	for _, r := range expStr {
		if r < '0' || r > '9' {
			return time.Time{}, ErrActivationInvalid
		}
	}
	for _, r := range randStr {
		switch {
		case r >= 'A' && r <= 'Z', r >= 'a' && r <= 'z', r >= '0' && r <= '9':
		default:
			return time.Time{}, ErrActivationInvalid
		}
	}
	exp, err := strconv.ParseInt(expStr, 10, 64)
	if err != nil {
		return time.Time{}, ErrActivationInvalid
	}
	return time.Unix(exp, 0), nil
}

// deriveBindPassword turns a token into the bind password of the entry it was
// issued for. The uid is part of the input, so a token is worthless for any
// other entry. The result is 43 characters, well below bcrypt's 72-byte limit.
func deriveBindPassword(secret, uid, token string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(uid + "." + token))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// newActivation issues a token for uid and returns it with the userPassword
// value to store.
func (s *Service) newActivation(uid string) (*Activation, string, error) {
	if !s.cfg.ActivationEnabled() {
		return nil, "", ErrActivationDisabled
	}
	// Activate only accepts names weft itself would create, so a link for any
	// other name could never be redeemed.
	if err := validName(s.cfg.UserIDAttr, uid); err != nil {
		return nil, "", err
	}
	// The admin uid logs in as admin dn; a link must not become a way to that.
	if s.cfg.IsAdminUID(uid) {
		return nil, "", fmt.Errorf("activation links are not available for the admin uid %q", uid)
	}
	exp := s.now().Add(s.cfg.ActivationLinkTTL.D()).Truncate(time.Second)
	token := newActivationToken(exp)
	hash, err := password.Hash(deriveBindPassword(s.cfg.ActivationSecret, uid, token), s.cfg.BcryptCost)
	if err != nil {
		return nil, "", err
	}
	return &Activation{Token: token, Expires: exp}, hash, nil
}

// IssueActivation replaces an existing user's password with a pending
// activation and returns the new link's token. The previous password -- or a
// previous link -- stops working at once. Authorization is the directory's job;
// in practice c is the admin's connection.
func (s *Service) IssueActivation(ctx context.Context, c directory.Conn, uid string) (*Activation, error) {
	act, hash, err := s.newActivation(uid)
	if err != nil {
		return nil, err
	}
	if err := c.SetActivation(ctx, uid, hash, act.Expires); err != nil {
		return nil, err
	}
	return act, nil
}

// RenameUser changes a user's uid. An outstanding activation link does not
// survive that: the uid is part of what the link's bind password is derived
// from, so afterwards the link fits neither name. Where the directory records
// pending activations (activation marker attribute), RenameUser sees that and issues
// a new link for the new uid, which the caller must hand on. A nil Activation
// means there was no link to replace -- or, without the marker, none weft could
// know of.
//
// If the rename succeeds and the new link cannot be issued, the error wraps
// ErrRenamedWithoutLink: the user exists under the new uid, still marked as
// pending, with a link that no longer works.
func (s *Service) RenameUser(ctx context.Context, c directory.Conn, oldUID, newUID string) (*Activation, error) {
	if err := validName(s.cfg.UserIDAttr, newUID); err != nil {
		return nil, err
	}
	// The admin logs in by uid, and admin dn names the entry that login binds
	// as. Renaming that entry leaves the admin without one; renaming another
	// user onto the admin uid creates an account nobody can log in to, since
	// that name always means the admin.
	if s.cfg.IsAdminEntry(oldUID) {
		return nil, ErrAdminEntry
	}
	if s.cfg.IsAdminUID(newUID) {
		return nil, ErrAdminUIDTaken
	}
	pending := false
	if s.cfg.ActivationMarkerEnabled() {
		u, err := c.GetUser(ctx, oldUID)
		if err != nil {
			return nil, err
		}
		// An expired link is dead already; its marker travels with the entry
		// and keeps saying so.
		pending = s.now().Before(u.ActivationExpires)
	}
	if err := c.RenameUID(ctx, oldUID, newUID); err != nil {
		return nil, err
	}
	if !pending {
		return nil, nil
	}
	act, err := s.IssueActivation(ctx, c, newUID)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrRenamedWithoutLink, err)
	}
	return act, nil
}

// Activate redeems a link: it binds as uid with the password derived from
// token, sets a freshly generated password and returns it. It needs no session
// and no admin -- the user writes their own userPassword, and with it turns the
// marker of the pending activation into a note of when it was redeemed, if the
// directory keeps one.
func (s *Service) Activate(ctx context.Context, dir directory.Directory, uid, token string) (string, error) {
	if !s.cfg.ActivationEnabled() {
		return "", ErrActivationDisabled
	}
	// ValidName also keeps the uid in the one spelling the derivation was fed
	// (a directory would bind "Alice" as "alice").
	if !ValidName(uid) || s.cfg.IsAdminUID(uid) {
		return "", ErrActivationInvalid
	}
	exp, err := parseActivationToken(token)
	if err != nil {
		return "", err
	}
	if !s.now().Before(exp) {
		return "", ErrActivationExpired
	}

	// One activation per uid at a time: two concurrent requests with the same
	// link would otherwise both bind and write two passwords, of which only the
	// last one counts. The second now finds the link used up.
	unlock := s.activating.lock(uid)
	defer unlock()

	c, err := dir.BindUser(ctx, uid, deriveBindPassword(s.cfg.ActivationSecret, uid, token))
	if err != nil {
		if errors.Is(err, directory.ErrInvalidCredentials) {
			return "", ErrActivationInvalid
		}
		return "", err
	}
	defer c.Close()

	pw := password.Generate()
	hash, err := password.Hash(pw, s.cfg.BcryptCost)
	if err != nil {
		return "", err
	}
	if err := c.CompleteActivation(ctx, uid, hash, s.now()); err != nil {
		return "", err
	}
	return pw, nil
}

// keyedMutex serialises work per key. Entries exist only while a key is held or
// waited for, so it holds no state between requests.
type keyedMutex struct {
	mu sync.Mutex
	m  map[string]*keyedEntry
}

type keyedEntry struct {
	mu   sync.Mutex
	refs int
}

// lock blocks until key is free and returns the function that releases it.
func (k *keyedMutex) lock(key string) (unlock func()) {
	k.mu.Lock()
	if k.m == nil {
		k.m = map[string]*keyedEntry{}
	}
	e := k.m[key]
	if e == nil {
		e = &keyedEntry{}
		k.m[key] = e
	}
	e.refs++
	k.mu.Unlock()

	e.mu.Lock()
	return func() {
		e.mu.Unlock()
		k.mu.Lock()
		if e.refs--; e.refs == 0 {
			delete(k.m, key)
		}
		k.mu.Unlock()
	}
}
