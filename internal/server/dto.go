package server

import (
	"time"

	"weft/internal/directory"
	"weft/internal/service"
)

// --- response DTOs ---

type meDTO struct {
	UID     string `json:"uid"`
	IsAdmin bool   `json:"isAdmin"`
	CSRF    string `json:"csrf"`
	// NeedsSetup tells the SPA to show the setup wizard instead of the app:
	// this admin is logged in, but the base structure is missing. Only ever
	// true for admin sessions (see handleLogin).
	NeedsSetup bool `json:"needsSetup"`
}

// healthDTO is the /healthz body. Deliberately contentless beyond the verdict:
// the endpoint is unauthenticated, so it must not describe the deployment.
// Monitors should key on the HTTP status code; the fields are for humans
// reading a curl.
type healthDTO struct {
	Status string `json:"status"` // "ok" | "down"
	LDAP   string `json:"ldap"`   // "up" | "down"
}

// setupStatusDTO is the pre-login answer: reachability plus the admin identity
// and weft's version, both shown on the login screen. It says nothing about
// the directory's contents -- weft performs no unauthenticated reads.
type setupStatusDTO struct {
	Reachable bool   `json:"reachable"`
	AdminUID  string `json:"adminUid"`
	AdminDN   string `json:"adminDn"`
	Version   string `json:"version,omitempty"`
}

type posixDTO struct {
	UIDNumber     int    `json:"uidNumber"`
	GIDNumber     int    `json:"gidNumber"`
	HomeDirectory string `json:"homeDirectory"`
	LoginShell    string `json:"loginShell"`
	Gecos         string `json:"gecos,omitempty"`
}

type mailDTO struct {
	Mail    string   `json:"mail"`
	Aliases []string `json:"aliases,omitempty"`
}

type userDTO struct {
	UID         string            `json:"uid"`
	CN          string            `json:"cn"`
	SN          string            `json:"sn"`
	GivenName   string            `json:"givenName,omitempty"`
	DisplayName string            `json:"displayName,omitempty"`
	POSIX       *posixDTO         `json:"posix,omitempty"`
	Mail        *mailDTO          `json:"mail,omitempty"`
	Extra       map[string]string `json:"extra,omitempty"`
	// PendingActivation is set while the directory marks an activation link
	// as outstanding for the user (config: activation_marker_attr).
	PendingActivation *pendingActivationDTO `json:"pendingActivation,omitempty"`
	// ActivatedAt is when the user redeemed an activation link, as the
	// directory notes it (config: activation_marker_attr).
	ActivatedAt *time.Time `json:"activatedAt,omitempty"`
	// Locked is set for an account whose password is locked: it cannot log in
	// anywhere until it is unlocked or given a new password or link.
	Locked bool `json:"locked,omitempty"`
}

// pendingActivationDTO describes an activation link that has not been
// redeemed: when it stops working, and whether that moment has passed. An
// expired one leaves an account nobody can log in to until the admin issues a
// new link, sets a password or deletes the user.
type pendingActivationDTO struct {
	Expires time.Time `json:"expires"`
	Expired bool      `json:"expired"`
}

// activationDTO is a freshly issued activation link, minus the origin: the SPA
// builds the URL (<origin>/activate#uid=...&token=...), since only the browser
// knows the address weft is reached under. The token is not stored anywhere in
// this form -- it is in this response or nowhere.
type activationDTO struct {
	Token   string    `json:"token"`
	Expires time.Time `json:"expires"`
}

func toActivationDTO(a *service.Activation) *activationDTO {
	if a == nil {
		return nil
	}
	return &activationDTO{Token: a.Token, Expires: a.Expires.UTC()}
}

// createdUserDTO is the answer to POST /users: the user, plus whatever weft
// issued because the request carried no password.
type createdUserDTO struct {
	userDTO
	Activation *activationDTO `json:"activation,omitempty"`
	Password   string         `json:"password,omitempty"`
}

// renamedUserDTO is the answer to POST /users/{uid}/rename. A rename
// invalidates an outstanding activation link (the uid is part of what it is
// derived from). Activation carries the replacement weft issued for the new
// uid; ActivationLost says that there was a link and no replacement could be
// issued, so the admin has to issue one.
type renamedUserDTO struct {
	OK             bool           `json:"ok"`
	Activation     *activationDTO `json:"activation,omitempty"`
	ActivationLost bool           `json:"activationLost,omitempty"`
}

// activateReq redeems an activation link.
type activateReq struct {
	UID   string `json:"uid"`
	Token string `json:"token"`
}

// activatedDTO is the one place the generated password is ever shown.
type activatedDTO struct {
	UID      string `json:"uid"`
	Password string `json:"password"`
}

type suggestedPasswordDTO struct {
	Password string `json:"password"`
}

type groupDTO struct {
	CN        string   `json:"cn"`
	GIDNumber int      `json:"gidNumber"`
	MemberUID []string `json:"memberUid"`
}

func toUserDTO(u *directory.User) userDTO {
	d := userDTO{
		UID: u.UID, CN: u.CN, SN: u.SN,
		GivenName: u.GivenName, DisplayName: u.DisplayName,
	}
	if u.POSIX != nil {
		d.POSIX = &posixDTO{
			UIDNumber: u.POSIX.UIDNumber, GIDNumber: u.POSIX.GIDNumber,
			HomeDirectory: u.POSIX.HomeDirectory, LoginShell: u.POSIX.LoginShell,
			Gecos: u.POSIX.Gecos,
		}
	}
	if u.Mail != nil {
		d.Mail = &mailDTO{Mail: u.Mail.Mail, Aliases: u.Mail.Aliases}
	}
	d.Extra = u.Extra
	d.Locked = u.Locked
	if !u.ActivatedAt.IsZero() {
		at := u.ActivatedAt.UTC()
		d.ActivatedAt = &at
	}
	if !u.ActivationExpires.IsZero() {
		d.PendingActivation = &pendingActivationDTO{
			Expires: u.ActivationExpires.UTC(),
			Expired: !time.Now().Before(u.ActivationExpires),
		}
	}
	return d
}

func toUserDTOs(us []directory.User) []userDTO {
	out := make([]userDTO, len(us))
	for i := range us {
		out[i] = toUserDTO(&us[i])
	}
	return out
}

// userListDTO is the paginated /users response: the directory is searched in
// full server-side (LDAP has no offset-based pagination), but only the
// requested page is sent to the browser, alongside enough metadata to render
// page controls without a second round-trip.
type userListDTO struct {
	Users    []userDTO `json:"users"`
	Total    int       `json:"total"`
	Page     int       `json:"page"`
	PageSize int       `json:"pageSize"`
	// Counts says how many of the users matching the search term are in a
	// state worth pointing out, independent of the status filter the page was
	// narrowed by.
	Counts userCountsDTO `json:"counts"`
}

// userCountsDTO counts users by state. Pending includes Expired; both stay
// zero without activation_marker_attr.
type userCountsDTO struct {
	Pending int `json:"pending"`
	Expired int `json:"expired"`
	Locked  int `json:"locked"`
}

func toGroupDTO(g *directory.Group) groupDTO {
	m := g.MemberUID
	if m == nil {
		m = []string{}
	}
	return groupDTO{CN: g.CN, GIDNumber: g.GIDNumber, MemberUID: m}
}

func toGroupDTOs(gs []directory.Group) []groupDTO {
	out := make([]groupDTO, len(gs))
	for i := range gs {
		out[i] = toGroupDTO(&gs[i])
	}
	return out
}

// --- request DTOs ---

type posixReq struct {
	UIDNumber     int    `json:"uidNumber"`
	GIDNumber     int    `json:"gidNumber"`
	HomeDirectory string `json:"homeDirectory"`
	LoginShell    string `json:"loginShell"`
	Gecos         string `json:"gecos"`
	PrimaryGroup  string `json:"primaryGroup"`
}

func (p *posixReq) toInput() *service.POSIXInput {
	if p == nil {
		return nil
	}
	return &service.POSIXInput{
		UIDNumber: p.UIDNumber, GIDNumber: p.GIDNumber,
		HomeDirectory: p.HomeDirectory, LoginShell: p.LoginShell,
		Gecos: p.Gecos, PrimaryGroup: p.PrimaryGroup,
	}
}

type mailReq struct {
	Mail    string   `json:"mail"`
	Aliases []string `json:"aliases"`
}

func (m *mailReq) toProfile() *directory.MailProfile {
	if m == nil {
		return nil
	}
	return &directory.MailProfile{Mail: m.Mail, Aliases: m.Aliases}
}

type createUserReq struct {
	UID         string `json:"uid"`
	CN          string `json:"cn"`
	SN          string `json:"sn"`
	GivenName   string `json:"givenName"`
	DisplayName string `json:"displayName"`
	// Password is optional. Without it weft issues the credential itself: a
	// generated password if GeneratePassword is set, otherwise an activation
	// link (if activation_secret is configured; an error if not).
	Password         string            `json:"password"`
	GeneratePassword bool              `json:"generatePassword"`
	POSIX            *posixReq         `json:"posix"`
	Mail             *mailReq          `json:"mail"`
	Extra            map[string]string `json:"extra"`
}

func (r createUserReq) toNewUser() service.NewUser {
	return service.NewUser{
		UID: r.UID, CN: r.CN, SN: r.SN,
		GivenName: r.GivenName, DisplayName: r.DisplayName,
		Password: r.Password, GeneratePassword: r.GeneratePassword,
		POSIX: r.POSIX.toInput(), Mail: r.Mail.toProfile(),
		Extra: r.Extra,
	}
}

type updateUserReq struct {
	CN          string            `json:"cn"`
	SN          string            `json:"sn"`
	GivenName   string            `json:"givenName"`
	DisplayName string            `json:"displayName"`
	POSIX       *posixReq         `json:"posix"`
	Mail        *mailReq          `json:"mail"`
	Extra       map[string]string `json:"extra"`
}

// --- bulk import ---

// importRowReq is one user to create. Row is the client's index into the
// original file, echoed back so results can be correlated across chunks.
type importRowReq struct {
	Row int `json:"row"`
	createUserReq
}

// lookupUsersReq asks which users already hold one of these names, addresses
// or numbers (POST /users/lookup): the import wizard's question, answered
// without handing out the whole directory.
type lookupUsersReq struct {
	UIDs        []string `json:"uids"`
	UIDPrefixes []string `json:"uidPrefixes"`
	Mails       []string `json:"mails"`
	UIDNumbers  []int    `json:"uidNumbers"`
}

// lookupUsersDTO lists every user matching at least one key of the request.
type lookupUsersDTO struct {
	Users []userDTO `json:"users"`
}

type importReq struct {
	Rows []importRowReq `json:"rows"`
}

// importResultDTO reports the outcome of one row. Status is one of "created",
// "exists" (uid taken, row skipped), "invalid" (validation failed, batch
// continues), "error" (infrastructure failure; the rest of the chunk is
// "skipped"). A created row without a password of its own carries what weft
// issued instead: the activation link's token, or the generated password.
type importResultDTO struct {
	Row        int            `json:"row"`
	UID        string         `json:"uid"`
	Status     string         `json:"status"`
	Error      string         `json:"error,omitempty"`
	User       *userDTO       `json:"user,omitempty"`
	Activation *activationDTO `json:"activation,omitempty"`
	Password   string         `json:"password,omitempty"`
}

type importRespDTO struct {
	Results []importResultDTO `json:"results"`
}

type createGroupReq struct {
	CN        string `json:"cn"`
	GIDNumber int    `json:"gidNumber"`
}

type memberReq struct {
	UID string `json:"uid"`
}

type passwordReq struct {
	OldPassword string `json:"oldPassword"`
	NewPassword string `json:"newPassword"`
}

type loginReq struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// metaDTO exposes non-sensitive defaults so the SPA can pre-fill forms.
type metaDTO struct {
	BaseDN string `json:"baseDn"`
	// UserIDAttr is "uid" (default) or "cn": which LDAP attribute is the
	// user's naming/identifier attribute. The SPA hides the separate cn
	// display field and relabels the identity input when it's "cn", since
	// the two can't hold different values in that mode (see service.go).
	UserIDAttr    string `json:"userIdAttr"`
	PeopleOU      string `json:"peopleOu"`
	GroupsOU      string `json:"groupsOu"`
	PrimaryGroup  string `json:"primaryGroup"`
	DefaultShell  string `json:"defaultShell"`
	HomeTemplate  string `json:"homeTemplate"`
	UIDMin        int    `json:"uidMin"`
	UIDMax        int    `json:"uidMax"`
	GIDMin        int    `json:"gidMin"`
	GIDMax        int    `json:"gidMax"`
	MaxPwdLength  int    `json:"maxPasswordLength"`
	MailAttr      string `json:"mailAttr"`
	MailAliasAttr string `json:"mailAliasAttr"`
	// SessionTimeoutSeconds drives the SPA's inactivity auto-logout.
	SessionTimeoutSeconds int `json:"sessionTimeoutSeconds"`
	// UserAttrs describes the configured extra attributes so the SPA can
	// render their form fields generically.
	UserAttrs []userAttrDTO `json:"userAttrs"`
	// TestUserGenerator gates the "generate test users" option in the bulk
	// import wizard (config: enable_test_user_generator).
	TestUserGenerator bool `json:"testUserGenerator"`
	// TestUserMailDomain is the parent domain of generated test users' mail
	// addresses (config: test_user_mail_domain); empty without the generator.
	TestUserMailDomain string `json:"testUserMailDomain,omitempty"`
	// AdminCanChangeOwnPassword gates "Mein Passwort" in the admin session
	// (config: admin_can_change_own_password).
	AdminCanChangeOwnPassword bool `json:"adminCanChangeOwnPassword"`
	// ActivationEnabled tells the SPA that users can be created without a
	// password (config: activation_secret); ActivationLinkTTLSeconds is how
	// long a link then stays redeemable (config: activation_link_ttl).
	ActivationEnabled        bool `json:"activationEnabled"`
	ActivationLinkTTLSeconds int  `json:"activationLinkTtlSeconds"`
	// ActivationMarker tells the SPA that users carry pendingActivation while
	// their link is outstanding (config: activation_marker_attr), so it can
	// offer the filter for them.
	ActivationMarker bool `json:"activationMarker"`
}

type userAttrDTO struct {
	Attr     string              `json:"attr"`
	LabelDE  string              `json:"labelDe"`
	LabelEN  string              `json:"labelEn"`
	Required bool                `json:"required"`
	Default  string              `json:"default,omitempty"`
	Options  []userAttrOptionDTO `json:"options,omitempty"`
}

type userAttrOptionDTO struct {
	Value   string `json:"value"`
	LabelDE string `json:"labelDe"`
	LabelEN string `json:"labelEn"`
}
