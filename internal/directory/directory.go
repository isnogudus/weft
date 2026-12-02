// Package directory abstracts the external LDAP server behind an interface so
// that server-specific behaviour (ldapd vs OpenLDAP) is isolated and the
// application logic is testable against a Fake.
//
// Authorization is performed by the directory server, not by this package: each
// weft session holds one Conn bound as the logged-in identity (passthrough
// bind). For OpenBSD ldapd that means the rootdn (admin) may write anything,
// while a regular user may only modify their own entry ("by self" ACL). The
// Fake mirrors this so tests exercise the same authorization expectations.
package directory

import (
	"context"
	"errors"
	"time"
)

// Sentinel errors. Implementations wrap these so callers can use errors.Is.
var (
	// ErrInvalidCredentials is returned by Bind when the DN/password is rejected.
	ErrInvalidCredentials = errors.New("directory: invalid credentials")
	// ErrNotFound is returned when a user or group does not exist.
	ErrNotFound = errors.New("directory: not found")
	// ErrAlreadyExists is returned when creating an entry whose RDN is taken.
	ErrAlreadyExists = errors.New("directory: already exists")
	// ErrPermission is returned when the bound identity may not perform the op.
	ErrPermission = errors.New("directory: insufficient access")
	// ErrNotProvisioned is returned by operations when the base structure
	// (ou=people, ou=groups, default group) is missing -- triggers setup mode.
	ErrNotProvisioned = errors.New("directory: base structure not provisioned")
	// ErrRangeExhausted is returned when no free uid/gid number is available.
	ErrRangeExhausted = errors.New("directory: id range exhausted")
	// ErrNoPassword is returned by SetLocked when the entry has no userPassword
	// (or none the bound identity can read), so there is nothing to lock.
	ErrNoPassword = errors.New("directory: entry has no password")
	// ErrPasswordFormat is returned by SetLocked when a userPassword value is
	// in a scheme weft does not lock on this server (see LockSchemes).
	ErrPasswordFormat = errors.New("directory: password format cannot be locked")
)

// Directory is the entry point: it knows how to bind. All data operations are
// performed through the returned Conn, scoped to the bound identity.
type Directory interface {
	// BindUser binds as uid=<uid>,ou=people,<base> using the supplied password.
	// Returns ErrInvalidCredentials on failure.
	BindUser(ctx context.Context, uid, password string) (Conn, error)

	// BindAdmin binds as the configured admin DN (the ldapd rootdn).
	BindAdmin(ctx context.Context, password string) (Conn, error)

	// Ping reports whether the directory server is reachable. It opens and
	// closes a connection without binding and without searching, so its answer
	// depends only on network/TLS, never on the server's ACLs.
	Ping(ctx context.Context) error
}

// Conn is a connection bound as a specific identity. It is not safe for
// concurrent use; each weft session owns one Conn. Close releases it.
//
// Password hashes are opaque to weft: it hashes client-side, writes the result
// and leaves verification to the directory server, on bind. No method returns
// userPassword, and weft never reads it to display, compare or verify it. It
// is read in two places, both as the admin (the rootdn, which bypasses ACLs):
// RenameUID on ldapd, which has no ModifyDN and must copy the value verbatim
// into the new entry, and the account lock, which rewrites the value in place
// (SetLocked) and tells from it whether an entry is locked (User.Locked). That
// is why "by self =w" suffices on userPassword. Apart from the lock weft does
// not restore an entry's previous userPassword value: putting an old password
// back hashes the plaintext again (bcrypt), so the stored value changes even
// though the password does not.
type Conn interface {
	// WhoAmI returns the DN this connection is bound as.
	WhoAmI() string
	// IsAdmin reports whether this connection is bound as the admin (rootdn).
	IsAdmin() bool

	// Provisioned reports whether the base structure (the people OU) exists.
	// It is answered over this bound connection -- weft never reads the
	// directory anonymously, so servers may deny anonymous access entirely.
	Provisioned(ctx context.Context) (bool, error)

	// --- Users ---

	// ListUsers returns all users. The optional substring term filters on uid,
	// cn and displayName (case-insensitive); empty term returns everything.
	ListUsers(ctx context.Context, term string) ([]User, error)
	// FindUsers returns the users matching at least one key of q, sorted by
	// uid. It is how to ask "are these names, addresses or numbers taken?"
	// without reading the whole directory: the server is asked for the
	// matches only. An empty query finds nobody.
	FindUsers(ctx context.Context, q UserQuery) ([]User, error)
	GetUser(ctx context.Context, uid string) (*User, error)
	// CreateUser adds the user with the given pre-hashed userPassword value
	// (e.g. "{CRYPT}$2b$..."). hashedPassword must not be empty. A non-zero
	// u.ActivationExpires is noted in the entry as its activation marker, if
	// marking is configured.
	CreateUser(ctx context.Context, u User, hashedPassword string) error
	UpdateUser(ctx context.Context, u User) error
	DeleteUser(ctx context.Context, uid string) error

	// SetPassword sets userPassword to the given pre-hashed value (e.g.
	// "{CRYPT}$2b$...."). weft always hashes client-side; the directory never
	// hashes on write (see Conn on reading hashes back).
	//
	// A password ends a pending activation, so the entry's "link outstanding"
	// marker is removed in the same modify; a note of an earlier activation
	// stays. For a user writing their own entry that takes write access to the
	// marker attribute; where the directory refuses it, the password is still
	// set and the marker stays behind (logged).
	SetPassword(ctx context.Context, uid, hashedPassword string) error
	// CompleteActivation is SetPassword for the request that redeems an
	// activation link: in the same modify the marker changes from "link
	// outstanding" to a signed "activated at at", if marking is configured.
	// It runs on the user's own connection and falls back like SetPassword
	// where the directory refuses the marker.
	CompleteActivation(ctx context.Context, uid, hashedPassword string, at time.Time) error
	// SetActivation puts an existing user into the pending state: userPassword
	// becomes the given pre-hashed value -- the hash of the bind password
	// derived from an activation link -- and the entry's activation marker
	// notes expires, if marking is configured.
	SetActivation(ctx context.Context, uid, hashedPassword string, expires time.Time) error
	// SetLocked locks or unlocks a user's account by rewriting userPassword in
	// place (see LockPassword): a locked entry keeps its password but cannot
	// bind, and unlocking makes that password work again. Setting the state
	// the entry is already in changes nothing. Locking fails with
	// ErrNoPassword or ErrPasswordFormat when there is nothing weft could
	// lock. SetPassword and SetActivation replace userPassword and thereby end
	// a lock.
	SetLocked(ctx context.Context, uid string, locked bool) error
	// SetAdminPassword sets userPassword on the configured admin DN itself.
	// That only works when admin_dn names a real entry; a synthetic rootdn
	// (password in ldapd.conf / olcRootPW) has none and yields ErrNotFound.
	SetAdminPassword(ctx context.Context, hashedPassword string) error

	// RenameUID changes a user's uid. OpenLDAP renames via ModifyDN (atomic for
	// the entry); ldapd has no ModifyDN, so there the implementation performs
	// add-new -> fixup memberUid in all supplementary groups -> delete-old (not
	// atomic; see README). Both fix up memberUid afterwards, and both sign
	// the note of a redeemed activation link for the new uid (see
	// Markers.Renamed).
	RenameUID(ctx context.Context, oldUID, newUID string) error

	// CreateBaseDN creates the base/suffix entry itself (e.g. dc=example,dc=org).
	// ldapd does not auto-create the namespace suffix, so children cannot be
	// added until it exists. Used by the setup wizard before CreateOU. Returns
	// ErrAlreadyExists if the base is already present.
	CreateBaseDN(ctx context.Context) error

	// CreateOU creates an organizationalUnit "ou=<name>,<base>". Used by the
	// setup wizard. Returns ErrAlreadyExists if it is already present.
	CreateOU(ctx context.Context, name string) error

	// --- Groups ---

	ListGroups(ctx context.Context) ([]Group, error)
	GetGroup(ctx context.Context, cn string) (*Group, error)
	CreateGroup(ctx context.Context, g Group) error
	DeleteGroup(ctx context.Context, cn string) error
	AddMember(ctx context.Context, cn, uid string) error
	RemoveMember(ctx context.Context, cn, uid string) error

	// EffectiveGroups returns the user's primary group (matched via the user's
	// gidNumber) plus every posixGroup listing the uid in memberUid.
	EffectiveGroups(ctx context.Context, uid string) ([]Group, error)

	// --- ID allocation ---

	// AllocateUIDNumber / AllocateGIDNumber return the next free number within
	// the configured range. Callers must serialise allocation with an app-side
	// lock (ldapd has no atomic counters).
	AllocateUIDNumber(ctx context.Context) (int, error)
	AllocateGIDNumber(ctx context.Context) (int, error)

	// Close releases the underlying connection.
	Close() error
}
