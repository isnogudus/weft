// Package service holds the application logic that sits between the HTTP layer
// and the directory: input validation, password hashing, POSIX defaults and
// collision-safe uid/gid allocation. It is directory-agnostic and tested
// against the Fake.
package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"weft/internal/config"
	"weft/internal/directory"
	"weft/internal/password"
)

// Service orchestrates writes. A single instance is shared across requests; its
// allocMu serialises uid/gid allocation since ldapd has no atomic counters.
type Service struct {
	cfg     config.Config
	allocMu sync.Mutex

	now        func() time.Time // the clock activation expiry is judged by
	activating keyedMutex       // one activation per uid at a time
}

// New returns a Service for the given configuration.
func New(cfg config.Config) *Service { return &Service{cfg: cfg, now: time.Now} }

// Cfg exposes the configuration to the HTTP layer.
func (s *Service) Cfg() config.Config { return s.cfg }

// POSIXInput carries the optional POSIX profile for a create/update. Zero
// UIDNumber/GIDNumber mean "allocate" / "use primary group".
type POSIXInput struct {
	UIDNumber     int
	GIDNumber     int
	HomeDirectory string
	LoginShell    string
	Gecos         string
	PrimaryGroup  string // "" -> configured default
}

// NewUser is the input for CreateUser.
type NewUser struct {
	UID         string
	CN          string
	SN          string
	GivenName   string
	DisplayName string
	// Password is the password to set. Leave it empty to have weft come up
	// with the credential: a generated password if GeneratePassword is set,
	// otherwise a pending activation (if activation links are configured).
	Password         string
	GeneratePassword bool
	POSIX            *POSIXInput
	Mail             *directory.MailProfile
	// Extra holds values for the configured extra attributes (config.UserAttrs),
	// keyed by LDAP attribute name. Unknown keys are rejected.
	Extra map[string]string
}

// CreateUser validates input, allocates POSIX ids if needed, hashes the
// password and writes the entry. Allocation + write run under allocMu so two
// concurrent creates cannot pick the same uidNumber.
//
// Without NewUser.Password the returned Issued carries what weft chose instead
// -- the activation link's token or the generated password. Neither is stored
// anywhere in the clear, so the caller must hand it on now.
func (s *Service) CreateUser(ctx context.Context, c directory.Conn, in NewUser) (*directory.User, Issued, error) {
	if err := validName("uid", in.UID); err != nil {
		return nil, Issued{}, err
	}
	s.collapseCNToUID(&in)
	if err := validText("cn", in.CN); err != nil {
		return nil, Issued{}, err
	}
	if err := validText("sn", in.SN); err != nil {
		return nil, Issued{}, err
	}
	extra, err := s.normalizeExtra(s.withExtraDefaults(in.Extra))
	if err != nil {
		return nil, Issued{}, err
	}
	hash, issued, err := s.newCredential(in)
	if err != nil {
		return nil, Issued{}, err
	}

	u := directory.User{
		UID:         in.UID,
		CN:          in.CN,
		SN:          in.SN,
		GivenName:   in.GivenName,
		DisplayName: in.DisplayName,
		Mail:        normalizeMail(in.Mail),
		Extra:       extra,
	}

	if in.POSIX != nil {
		s.allocMu.Lock()
		defer s.allocMu.Unlock()
		p, err := s.resolvePOSIX(ctx, c, in.UID, *in.POSIX, 0)
		if err != nil {
			return nil, Issued{}, err
		}
		u.POSIX = p
	}

	if issued.Activation != nil && s.cfg.ActivationMarkerEnabled() {
		u.ActivationExpires = issued.Activation.Expires
	}

	if err := c.CreateUser(ctx, u, hash); err != nil {
		return nil, Issued{}, err
	}
	return &u, issued, nil
}

// newCredential decides what goes into a new user's userPassword: the hash of
// the password the caller chose, of a generated one, or -- for a pending
// activation -- of the bind password derived from the link's token.
func (s *Service) newCredential(in NewUser) (hash string, issued Issued, err error) {
	switch {
	case in.Password != "" && in.GeneratePassword:
		return "", issued, errors.New("password and generatePassword exclude each other")
	case in.Password != "":
		hash, err = password.Hash(in.Password, s.cfg.BcryptCost)
	case in.GeneratePassword:
		issued.Password = password.Generate()
		hash, err = password.Hash(issued.Password, s.cfg.BcryptCost)
	case s.cfg.ActivationEnabled():
		issued.Activation, hash, err = s.newActivation(in.UID)
	default:
		err = password.ErrEmpty
	}
	if err != nil {
		return "", Issued{}, err
	}
	return hash, issued, nil
}

// resolvePOSIX fills in allocated/defaulted POSIX fields. currentUID is the uid
// whose existing uidNumber (if any) should be preserved when not overridden;
// pass 0/"" semantics via override fields. The caller must hold allocMu.
func (s *Service) resolvePOSIX(ctx context.Context, c directory.Conn, uid string, in POSIXInput, existingUIDNumber int) (*directory.POSIXProfile, error) {
	p := &directory.POSIXProfile{
		HomeDirectory: in.HomeDirectory,
		LoginShell:    in.LoginShell,
		Gecos:         in.Gecos,
	}
	if p.HomeDirectory == "" {
		p.HomeDirectory = s.cfg.HomeDir(uid)
	}
	if p.LoginShell == "" {
		p.LoginShell = s.cfg.DefaultShell
	}

	// uidNumber: explicit override > existing > freshly allocated.
	switch {
	case in.UIDNumber > 0:
		p.UIDNumber = in.UIDNumber
	case existingUIDNumber > 0:
		p.UIDNumber = existingUIDNumber
	default:
		n, err := c.AllocateUIDNumber(ctx)
		if err != nil {
			return nil, err
		}
		p.UIDNumber = n
	}

	// gidNumber: explicit override > primary group's gid.
	if in.GIDNumber > 0 {
		p.GIDNumber = in.GIDNumber
		return p, nil
	}
	primary := in.PrimaryGroup
	if primary == "" {
		primary = s.cfg.PrimaryGroup
	}
	g, err := c.GetGroup(ctx, primary)
	if err != nil {
		if errors.Is(err, directory.ErrNotFound) {
			return nil, fmt.Errorf("primary group %q does not exist", primary)
		}
		return nil, err
	}
	p.GIDNumber = g.GIDNumber
	return p, nil
}

// UpdateUser writes profile changes. Toggling the POSIX profile on allocates a
// uidNumber; existing POSIX numbers are preserved unless overridden.
func (s *Service) UpdateUser(ctx context.Context, c directory.Conn, in NewUser) (*directory.User, error) {
	s.collapseCNToUID(&in)
	if err := validText("cn", in.CN); err != nil {
		return nil, err
	}
	if err := validText("sn", in.SN); err != nil {
		return nil, err
	}
	extra, err := s.normalizeExtra(in.Extra)
	if err != nil {
		return nil, err
	}
	cur, err := c.GetUser(ctx, in.UID)
	if err != nil {
		return nil, err
	}
	u := directory.User{
		UID:         in.UID,
		CN:          in.CN,
		SN:          in.SN,
		GivenName:   in.GivenName,
		DisplayName: in.DisplayName,
		Mail:        normalizeMail(in.Mail),
		Extra:       extra,
	}
	if in.POSIX != nil {
		s.allocMu.Lock()
		defer s.allocMu.Unlock()
		existing := 0
		if cur.POSIX != nil {
			existing = cur.POSIX.UIDNumber
		}
		p, err := s.resolvePOSIX(ctx, c, in.UID, *in.POSIX, existing)
		if err != nil {
			return nil, err
		}
		u.POSIX = p
	}
	if err := c.UpdateUser(ctx, u); err != nil {
		return nil, err
	}
	return &u, nil
}

// SetPassword hashes a new password and writes it for uid. Authorization is the
// directory's job (admin may set anyone's; a user only their own). A pending
// activation ends with it: the link stops working, and its marker is removed.
func (s *Service) SetPassword(ctx context.Context, c directory.Conn, uid, newPassword string) error {
	hash, err := password.Hash(newPassword, s.cfg.BcryptCost)
	if err != nil {
		return err
	}
	return c.SetPassword(ctx, uid, hash)
}

// SetLocked locks or unlocks a user's account. A locked account keeps its
// password but cannot bind -- not to weft and not to anything else that
// authenticates against the directory; unlocking makes the same password work
// again. A new password or a new activation link also ends a lock, since both
// replace what the lock is kept in. Sessions an application opened before the
// lock are that application's business.
func (s *Service) SetLocked(ctx context.Context, c directory.Conn, uid string, locked bool) error {
	if locked && s.cfg.IsAdminEntry(uid) {
		return ErrAdminEntry
	}
	return c.SetLocked(ctx, uid, locked)
}

// SetAdminPassword hashes a new password and writes it to the admin DN's own
// entry (see directory.Conn.SetAdminPassword).
func (s *Service) SetAdminPassword(ctx context.Context, c directory.Conn, newPassword string) error {
	hash, err := password.Hash(newPassword, s.cfg.BcryptCost)
	if err != nil {
		return err
	}
	return c.SetAdminPassword(ctx, hash)
}

// CreateGroup allocates a gidNumber (unless overridden) and creates the group.
func (s *Service) CreateGroup(ctx context.Context, c directory.Conn, cn string, gidOverride int) (*directory.Group, error) {
	if err := validName("cn", cn); err != nil {
		return nil, err
	}
	s.allocMu.Lock()
	defer s.allocMu.Unlock()
	gid := gidOverride
	if gid <= 0 {
		n, err := c.AllocateGIDNumber(ctx)
		if err != nil {
			return nil, err
		}
		gid = n
	}
	g := directory.Group{CN: cn, GIDNumber: gid}
	if err := c.CreateGroup(ctx, g); err != nil {
		return nil, err
	}
	return &g, nil
}

// collapseCNToUID makes cn track uid when the directory's naming attribute IS
// cn (config.UserIDAttr == "cn"): LDAP requires the RDN's value to be one of
// the entry's own cn values, so the two cannot diverge. In that mode the SPA
// has no separate cn/display-name field to submit; whatever it did send is
// overridden here rather than rejected as a mismatch.
func (s *Service) collapseCNToUID(in *NewUser) {
	if s.cfg.UserIDAttr == "cn" {
		in.CN = in.UID
	}
}

// withExtraDefaults fills in the configured default of every extra attribute
// the caller left empty. It is applied when an entry is created, so a new
// entry carries the default explicitly; an update leaves a missing attribute
// alone. The input map is not modified.
func (s *Service) withExtraDefaults(in map[string]string) map[string]string {
	var out map[string]string
	for _, a := range s.cfg.UserAttrs {
		if a.Default == "" || strings.TrimSpace(in[a.Attr]) != "" {
			continue
		}
		if out == nil {
			out = make(map[string]string, len(in)+1)
			for k, v := range in {
				out[k] = v
			}
		}
		out[a.Attr] = a.Default
	}
	if out == nil {
		return in
	}
	return out
}

// normalizeExtra validates the extra-attribute values against the configured
// [[user_attr]] definitions: unknown keys are rejected, required attributes
// must be present, values are trimmed and checked for control characters.
// Empty values are dropped (the directory layer clears the attribute).
func (s *Service) normalizeExtra(in map[string]string) (map[string]string, error) {
	for k := range in {
		if _, ok := s.cfg.UserAttrByName(k); !ok {
			return nil, fmt.Errorf("unknown extra attribute %q", k)
		}
	}
	out := make(map[string]string, len(in))
	for _, a := range s.cfg.UserAttrs {
		v := strings.TrimSpace(in[a.Attr])
		if v == "" {
			if a.Required {
				return nil, fmt.Errorf("%s must not be empty", a.Attr)
			}
			continue
		}
		if len(a.Options) > 0 && !a.HasOption(v) {
			return nil, fmt.Errorf("%s: %q is not one of the configured values", a.Attr, v)
		}
		if err := validText(a.Attr, v); err != nil {
			return nil, err
		}
		out[a.Attr] = v
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// normalizeMail drops a nil/empty mail profile.
func normalizeMail(m *directory.MailProfile) *directory.MailProfile {
	if m == nil {
		return nil
	}
	aliases := make([]string, 0, len(m.Aliases))
	for _, a := range m.Aliases {
		if a != "" {
			aliases = append(aliases, a)
		}
	}
	if m.Mail == "" && len(aliases) == 0 {
		return nil
	}
	return &directory.MailProfile{Mail: m.Mail, Aliases: aliases}
}
