package directory

import "time"

// Domain model for weft. These types are deliberately decoupled from any LDAP
// schema detail; the directory implementation maps them to ldapd objectClasses
// and attributes. See README for the concrete attribute mapping.

// UserQuery names the users FindUsers looks for: every user that matches at
// least one of its keys. Values are compared the way the directory compares
// them, without regard to case. Empty strings are ignored.
type UserQuery struct {
	UIDs        []string // the uid is exactly this
	UIDPrefixes []string // the uid starts with this
	Mails       []string // the primary address or an alias is this
	UIDNumbers  []int    // the POSIX uidNumber is this
}

// Keys returns the number of keys in the query.
func (q UserQuery) Keys() int {
	return len(q.UIDs) + len(q.UIDPrefixes) + len(q.Mails) + len(q.UIDNumbers)
}

// User is a directory user. The base profile is inetOrgPerson; the optional
// POSIX and Mail profiles can be switched on per user.
type User struct {
	UID         string // RDN, maps to attribute "uid"
	CN          string // common name (MUST on person)
	SN          string // surname (MUST on person)
	GivenName   string
	DisplayName string

	// POSIX is set when the user has a posixAccount profile (shell account).
	POSIX *POSIXProfile
	// Mail is set when the user has a mail profile.
	Mail *MailProfile

	// Extra holds the values of the configured extra attributes
	// (config.UserAttrs), keyed by LDAP attribute name. Only single-valued
	// string attributes are supported; absent/empty values are omitted.
	Extra map[string]string

	// ActivationExpires is set while the directory records an outstanding
	// activation link for the user (see ActivationMarker): the moment that
	// link stops being redeemable, which may already have passed. Zero means
	// no marker -- activated, never pending, or marking is not configured.
	// It is read back from the entry; CreateUser writes it, UpdateUser leaves
	// the marker alone whatever this field says.
	ActivationExpires time.Time
	// ActivatedAt is when the user redeemed an activation link, as noted in
	// the entry by that request and signed by weft (see ActivatedMarker).
	// Zero if there is no note that verifies -- the account never had a link,
	// got its password from the admin, marking is not configured, or the note
	// was removed or tampered with. Read back only; a new link clears it.
	ActivatedAt time.Time

	// Locked is set when the entry's password is locked (see LockPassword):
	// the account exists and keeps its password, but cannot bind. It is read
	// back from the entry, on the admin's connection only; CreateUser and
	// UpdateUser ignore it, SetLocked changes it.
	Locked bool
}

// HasPOSIX reports whether the user carries a POSIX profile.
func (u *User) HasPOSIX() bool { return u.POSIX != nil }

// HasMail reports whether the user carries a mail profile.
func (u *User) HasMail() bool { return u.Mail != nil }

// POSIXProfile holds the posixAccount attributes. uidNumber/gidNumber are
// allocated automatically (see internal/idalloc) but may be overridden by an
// admin.
type POSIXProfile struct {
	UIDNumber     int
	GIDNumber     int
	HomeDirectory string
	LoginShell    string
	Gecos         string
}

// MailProfile is deliberately slim: a primary address plus optional aliases.
// The concrete attribute set is configurable (see config.Mail).
type MailProfile struct {
	Mail    string
	Aliases []string
}

// Group is a posixGroup. Membership is uid-based via memberUid; it never holds
// DNs. A group may be empty.
type Group struct {
	CN        string // RDN, maps to attribute "cn"
	GIDNumber int
	MemberUID []string
}

// HasMember reports whether uid is a supplementary member of the group.
func (g *Group) HasMember(uid string) bool {
	for _, m := range g.MemberUID {
		if m == uid {
			return true
		}
	}
	return false
}
