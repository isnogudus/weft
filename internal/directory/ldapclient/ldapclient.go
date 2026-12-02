// Package ldapclient implements directory.Directory against a real LDAP
// server. Two server flavors are supported, selected by config
// (directory = "ldapd" | "openldap"):
//
//   - OpenBSD ldapd(8), the original target. Its verified quirks shape the
//     shared code: it has no ModifyDN (RenameUID is add-new -> fixup memberUid
//     -> delete-old), and it enforces loaded schema, so add/modify carry the
//     full objectClass chain and all MUST attributes.
//   - OpenLDAP (slapd). Standard LDAPv3 semantics; the only behavioural
//     difference in weft is RenameUID, which uses ModifyDN (atomic for the
//     entry) followed by the same memberUid fixup (memberUid values are plain
//     uid strings and do not rename with the entry).
//
// Everything else -- filters, objectClasses, {CRYPT} passwords, error mapping,
// id allocation -- is plain LDAP and identical for both. userPassword is
// written pre-hashed as "{CRYPT}$2b$..."; the server verifies it on bind. weft
// reads it back only as the admin, to copy it verbatim in an ldapd rename and
// for the account lock (see directory.Conn).
//
// Authorization is delegated to the server: each Conn is bound as the
// logged-in identity (admin = rootdn, otherwise the user's own DN). The
// server's ACLs decide what the bound identity may write; this package
// surfaces a denial as directory.ErrPermission.
package ldapclient

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-ldap/ldap/v3"

	"weft/internal/applog"
	"weft/internal/config"
	"weft/internal/directory"
	"weft/internal/idalloc"
)

// objectClass chains for the entries weft manages.
var (
	userClasses  = []string{"top", "person", "organizationalPerson", "inetOrgPerson"}
	posixClass   = "posixAccount"
	groupClasses = []string{"top", "posixGroup"}
)

// Directory dials and binds against the configured LDAP server.
type Directory struct {
	cfg     config.Config
	tlsCfg  *tls.Config              // built once at New(); nil for ldapi/plain
	dialRaw func() (net.Conn, error) // opens a raw (un-TLS'd) connection
	// markerKey signs and verifies the note of a redeemed activation link;
	// zero without activation_secret.
	markerKey directory.MarkerKey
}

// New returns a Directory for the given configuration. dialRaw opens a raw,
// un-TLS'd connection to the LDAP endpoint; pass nil to use the default network
// dialer (DNS + connect). Under privilege separation the worker passes a dialer
// that requests a connected fd from the monitor instead.
//
// It builds the TLS configuration up front -- reading the CA file or capturing
// the system trust store now -- so that no certificate file is read after the
// process is sandboxed (chroot/unveil) at startup.
func New(cfg config.Config, dialRaw func() (net.Conn, error)) (*Directory, error) {
	d := &Directory{cfg: cfg, dialRaw: dialRaw, markerKey: directory.NewMarkerKey(cfg.ActivationSecret)}
	if !cfg.IsLDAPI() && cfg.TLSMode != config.TLSPlain {
		t, err := buildTLSConfig(cfg)
		if err != nil {
			return nil, err
		}
		d.tlsCfg = t
	}
	if d.dialRaw == nil {
		network, address, err := cfg.DialTarget()
		if err != nil {
			return nil, err
		}
		d.dialRaw = func() (net.Conn, error) {
			return net.DialTimeout(network, address, 10*time.Second)
		}
	}
	return d, nil
}

// --- dialing / TLS ---

func buildTLSConfig(cfg config.Config) (*tls.Config, error) {
	u, err := url.Parse(cfg.LDAPURL)
	if err != nil {
		return nil, fmt.Errorf("ldap: parse url: %w", err)
	}
	t := &tls.Config{
		ServerName:         u.Hostname(),
		InsecureSkipVerify: cfg.InsecureSkipVerify, //nolint:gosec // opt-in via config/-insecure; warned at startup
		MinVersion:         tls.VersionTLS12,
	}
	if cfg.InsecureSkipVerify {
		return t, nil
	}
	if cfg.CACertFile != "" {
		pem, err := os.ReadFile(cfg.CACertFile)
		if err != nil {
			return nil, fmt.Errorf("ldap: read ca cert: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("ldap: no certs found in %s", cfg.CACertFile)
		}
		t.RootCAs = pool
		return t, nil
	}
	// Capture the system trust store now, before any sandbox locks the FS.
	pool, err := x509.SystemCertPool()
	if err != nil {
		return nil, fmt.Errorf("ldap: load system cert pool: %w", err)
	}
	t.RootCAs = pool
	return t, nil
}

// dial opens a raw connection (network or via the privsep monitor) and wraps it
// into an LDAP connection, applying TLS according to tls_mode.
func (d *Directory) dial() (*ldap.Conn, error) {
	raw, err := d.dialRaw()
	if err != nil {
		applog.Debugf("ldap: dial %s (%v)", d.cfg.LDAPURL, err)
		return nil, err
	}
	applog.Debugf("ldap: dial %s (tls_mode=%s)", d.cfg.LDAPURL, d.cfg.TLSMode)
	return d.wrap(raw)
}

// wrap turns a raw transport connection into a started *ldap.Conn. The
// connection's TLS handshake (if any) uses the pre-built tlsCfg, so no
// certificate file is read here -- important once the process is sandboxed.
func (d *Directory) wrap(raw net.Conn) (*ldap.Conn, error) {
	// ldapi (local socket) and explicit plain: no TLS.
	if d.cfg.IsLDAPI() || d.cfg.TLSMode == config.TLSPlain {
		l := ldap.NewConn(raw, false)
		l.Start()
		return l, nil
	}
	switch d.cfg.TLSMode {
	case config.TLSLDAPS:
		tconn := tls.Client(raw, d.tlsCfg)
		if err := tconn.Handshake(); err != nil {
			raw.Close()
			return nil, fmt.Errorf("ldap: tls handshake: %w", err)
		}
		l := ldap.NewConn(tconn, true)
		l.Start()
		return l, nil
	case config.TLSStartTLS:
		l := ldap.NewConn(raw, false)
		l.Start()
		if err := l.StartTLS(d.tlsCfg); err != nil {
			l.Close()
			return nil, fmt.Errorf("ldap: starttls: %w", err)
		}
		return l, nil
	default:
		raw.Close()
		return nil, fmt.Errorf("ldap: unknown tls mode %q", d.cfg.TLSMode)
	}
}

func (d *Directory) bind(dn, password string, admin bool) (directory.Conn, error) {
	c, err := d.dial()
	if err != nil {
		return nil, fmt.Errorf("ldap: dial: %w", err)
	}
	if err := c.Bind(dn, password); err != nil {
		applog.Debugf("ldap: bind %q%s", dn, errSuffix(err))
		c.Close()
		if ldap.IsErrorWithCode(err, ldap.LDAPResultInvalidCredentials) {
			return nil, directory.ErrInvalidCredentials
		}
		return nil, fmt.Errorf("ldap: bind: %w", err)
	}
	applog.Debugf("ldap: bind %q (admin=%v)", dn, admin)
	return &conn{d: d, lc: c, dn: dn, admin: admin}, nil
}

// BindUser binds as uid=<uid>,ou=people,<base>.
func (d *Directory) BindUser(_ context.Context, uid, password string) (directory.Conn, error) {
	return d.bind(d.cfg.UserDN(uid), password, false)
}

// BindAdmin binds as the configured admin DN (the server's rootdn).
func (d *Directory) BindAdmin(_ context.Context, password string) (directory.Conn, error) {
	return d.bind(d.cfg.AdminBindDN(), password, true)
}

// Ping reports reachability by opening and closing a connection. It performs
// no bind and no search: the answer must not depend on ACLs, which may deny
// anonymous access completely.
func (d *Directory) Ping(_ context.Context) error {
	c, err := d.dial()
	if err != nil {
		return fmt.Errorf("ldap: dial: %w", err)
	}
	return c.Close()
}

// --- conn ---

type conn struct {
	d     *Directory
	lc    *ldap.Conn
	dn    string
	admin bool
}

func (c *conn) WhoAmI() string { return c.dn }
func (c *conn) IsAdmin() bool  { return c.admin }
func (c *conn) Close() error   { return c.lc.Close() }

// --- operations (all LDAP traffic goes through these, so log_level = "debug"
// shows exactly what weft asked the server, and what it got back) ---
//
// Passwords never reach these lines: userPassword is written pre-hashed, and
// the value is not logged -- only the attribute names of a modify.

func (c *conn) search(req *ldap.SearchRequest) (*ldap.SearchResult, error) {
	res, err := c.lc.Search(req)
	if applog.Enabled(applog.LevelDebug) {
		n := 0
		if res != nil {
			n = len(res.Entries)
		}
		applog.Debugf("ldap: search base=%q scope=%d filter=%q -> %d entries%s",
			req.BaseDN, req.Scope, req.Filter, n, errSuffix(err))
	}
	return res, err
}

func (c *conn) add(req *ldap.AddRequest) error {
	err := c.lc.Add(req)
	applog.Debugf("ldap: add %q%s", req.DN, errSuffix(err))
	return err
}

func (c *conn) modify(req *ldap.ModifyRequest) error {
	err := c.lc.Modify(req)
	if applog.Enabled(applog.LevelDebug) {
		applog.Debugf("ldap: modify %q attrs=%v%s", req.DN, modifiedAttrs(req), errSuffix(err))
	}
	return err
}

func (c *conn) del(dn string) error {
	err := c.lc.Del(ldap.NewDelRequest(dn, nil))
	applog.Debugf("ldap: delete %q%s", dn, errSuffix(err))
	return err
}

func (c *conn) modifyDN(req *ldap.ModifyDNRequest) error {
	err := c.lc.ModifyDN(req)
	applog.Debugf("ldap: modifydn %q -> %q%s", req.DN, req.NewRDN, errSuffix(err))
	return err
}

// modifiedAttrs lists the attribute names a modify touches -- names only, never
// values, so userPassword hashes stay out of the log.
func modifiedAttrs(req *ldap.ModifyRequest) []string {
	out := make([]string, 0, len(req.Changes))
	for _, ch := range req.Changes {
		out = append(out, ch.Modification.Type)
	}
	return out
}

func errSuffix(err error) string {
	if err == nil {
		return ""
	}
	return fmt.Sprintf(" (%v)", err)
}

// Provisioned checks whether the people OU exists, over this bound connection.
// A server that hides the entry from the bound identity is indistinguishable
// from one where it is missing -- hence the check runs as the admin (rootdn),
// which bypasses ACLs on both supported servers.
func (c *conn) Provisioned(_ context.Context) (bool, error) {
	req := ldap.NewSearchRequest(
		c.d.cfg.PeopleDN(), ldap.ScopeBaseObject, ldap.NeverDerefAliases, 1, 0, false,
		"(objectClass=organizationalUnit)", []string{"ou"}, nil)
	res, err := c.search(req)
	if err != nil {
		if ldap.IsErrorWithCode(err, ldap.LDAPResultNoSuchObject) {
			return false, nil
		}
		return false, fmt.Errorf("ldap: provisioned check: %w", err)
	}
	return len(res.Entries) > 0, nil
}

// mapErr translates ldap result codes into directory sentinel errors.
func mapErr(err error) error {
	switch {
	case err == nil:
		return nil
	case ldap.IsErrorWithCode(err, ldap.LDAPResultNoSuchObject):
		return directory.ErrNotFound
	case ldap.IsErrorWithCode(err, ldap.LDAPResultEntryAlreadyExists):
		return directory.ErrAlreadyExists
	case ldap.IsErrorWithCode(err, ldap.LDAPResultInsufficientAccessRights):
		return directory.ErrPermission
	default:
		return err
	}
}

// --- users ---

var userAttrs = []string{
	"objectClass", "uid", "cn", "sn", "givenName", "displayName",
	"uidNumber", "gidNumber", "homeDirectory", "loginShell", "gecos",
}

func (c *conn) userSearchAttrs() []string {
	a := append([]string(nil), userAttrs...)
	a = append(a, c.d.cfg.MailAttr)
	if c.d.cfg.MailAliasAttr != "" {
		a = append(a, c.d.cfg.MailAliasAttr)
	}
	for _, ua := range c.d.cfg.UserAttrs {
		a = append(a, ua.Attr)
	}
	if c.d.cfg.ActivationMarkerEnabled() {
		a = append(a, c.d.cfg.ActivationMarkerAttr)
	}
	// Whether an account is locked shows in userPassword alone. Only the admin
	// is asked for it: users need no read access to their own hash, and a
	// locked user cannot bind to look anyway.
	if c.admin {
		a = append(a, "userPassword")
	}
	return a
}

func (c *conn) ListUsers(_ context.Context, term string) ([]directory.User, error) {
	filter := "(objectClass=inetOrgPerson)"
	if term != "" {
		t := ldap.EscapeFilter(term)
		filter = fmt.Sprintf("(&(objectClass=inetOrgPerson)(|(%s=*%s*)(cn=*%s*)(displayName=*%s*)))",
			c.d.cfg.UserIDAttr, t, t, t)
	}
	req := ldap.NewSearchRequest(
		c.d.cfg.PeopleDN(), ldap.ScopeSingleLevel, ldap.NeverDerefAliases, 0, 0, false,
		filter, c.userSearchAttrs(), nil)
	res, err := c.search(req)
	if err != nil {
		return nil, mapErr(err)
	}
	out := make([]directory.User, 0, len(res.Entries))
	for _, e := range res.Entries {
		out = append(out, *c.parseUser(e))
	}
	// LDAP servers return entries in no particular order; a stable sort here
	// is what makes server-side pagination (see handleListUsers) meaningful --
	// the fake directory already sorts the same way.
	sort.Slice(out, func(i, j int) bool { return out[i].UID < out[j].UID })
	return out, nil
}

// findTermsPerSearch bounds the filter of one search in FindUsers; a query
// with more keys becomes several searches on the same connection.
//
// Fewer searches are better: a server without an index on the attributes
// walks through every user once per search, so four searches of 50 terms cost
// more than one of 200 (190 ms against 120 ms with 11000 users in slapd). With
// OpenLDAP the limit is therefore generous -- slapd took 2000 terms in one
// filter without complaint. For ldapd it stays small: how large a request it
// accepts has not been verified.
func (c *conn) findTermsPerSearch() int {
	if c.d.cfg.Directory == config.DirectoryOpenLDAP {
		return 500
	}
	return 50
}

// findFilters returns the search filters that together match the users of q.
func (c *conn) findFilters(q directory.UserQuery) []string {
	var terms []string
	add := func(attr, value, suffix string) {
		if value != "" {
			terms = append(terms, "("+attr+"="+ldap.EscapeFilter(value)+suffix+")")
		}
	}
	for _, v := range q.UIDs {
		add(c.d.cfg.UserIDAttr, v, "")
	}
	for _, v := range q.UIDPrefixes {
		add(c.d.cfg.UserIDAttr, v, "*")
	}
	for _, v := range q.Mails {
		add(c.d.cfg.MailAttr, v, "")
		if c.d.cfg.MailAliasAttr != "" {
			add(c.d.cfg.MailAliasAttr, v, "")
		}
	}
	for _, n := range q.UIDNumbers {
		add("uidNumber", strconv.Itoa(n), "")
	}
	var filters []string
	for len(terms) > 0 {
		n := min(len(terms), c.findTermsPerSearch())
		filters = append(filters, "(&(objectClass=inetOrgPerson)(|"+strings.Join(terms[:n], "")+"))")
		terms = terms[n:]
	}
	return filters
}

func (c *conn) FindUsers(_ context.Context, q directory.UserQuery) ([]directory.User, error) {
	out := []directory.User{}
	seen := map[string]bool{}
	for _, filter := range c.findFilters(q) {
		req := ldap.NewSearchRequest(
			c.d.cfg.PeopleDN(), ldap.ScopeSingleLevel, ldap.NeverDerefAliases, 0, 0, false,
			filter, c.userSearchAttrs(), nil)
		res, err := c.search(req)
		if err != nil {
			return nil, mapErr(err)
		}
		for _, e := range res.Entries {
			// A user matching keys of two searches is reported once.
			if dn := strings.ToLower(e.DN); !seen[dn] {
				seen[dn] = true
				out = append(out, *c.parseUser(e))
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UID < out[j].UID })
	return out, nil
}

func (c *conn) GetUser(_ context.Context, uid string) (*directory.User, error) {
	req := ldap.NewSearchRequest(
		c.d.cfg.UserDN(uid), ldap.ScopeBaseObject, ldap.NeverDerefAliases, 1, 0, false,
		"(objectClass=inetOrgPerson)", c.userSearchAttrs(), nil)
	res, err := c.search(req)
	if err != nil {
		return nil, mapErr(err)
	}
	if len(res.Entries) == 0 {
		return nil, directory.ErrNotFound
	}
	return c.parseUser(res.Entries[0]), nil
}

// parseUser maps an entry to a User. Attribute names are matched without
// regard to case, as LDAP defines them: a server answers with its schema's
// spelling ("businessCategory"), which need not be the one in weft's config.
func (c *conn) parseUser(e *ldap.Entry) *directory.User {
	// When UserIDAttr is "cn", this and the CN field below read the SAME LDAP
	// attribute -- they naturally end up equal, which is correct: the RDN
	// value must be one of the entry's own cn values (see UpdateUser/CreateUser).
	u := &directory.User{
		UID:         e.GetEqualFoldAttributeValue(c.d.cfg.UserIDAttr),
		CN:          e.GetEqualFoldAttributeValue("cn"),
		SN:          e.GetEqualFoldAttributeValue("sn"),
		GivenName:   e.GetEqualFoldAttributeValue("givenName"),
		DisplayName: e.GetEqualFoldAttributeValue("displayName"),
	}
	if hasValue(e.GetEqualFoldAttributeValues("objectClass"), posixClass) {
		u.POSIX = &directory.POSIXProfile{
			UIDNumber:     atoi(e.GetEqualFoldAttributeValue("uidNumber")),
			GIDNumber:     atoi(e.GetEqualFoldAttributeValue("gidNumber")),
			HomeDirectory: e.GetEqualFoldAttributeValue("homeDirectory"),
			LoginShell:    e.GetEqualFoldAttributeValue("loginShell"),
			Gecos:         e.GetEqualFoldAttributeValue("gecos"),
		}
	}
	if m := c.parseMail(e); m != nil {
		u.Mail = m
	}
	if len(c.d.cfg.UserAttrs) > 0 {
		extra := make(map[string]string)
		for _, ua := range c.d.cfg.UserAttrs {
			if v := e.GetEqualFoldAttributeValue(ua.Attr); v != "" {
				extra[ua.Attr] = v
			}
		}
		if len(extra) > 0 {
			u.Extra = extra
		}
	}
	if c.d.cfg.ActivationMarkerEnabled() {
		m := directory.ParseMarkers(e.GetEqualFoldAttributeValues(c.d.cfg.ActivationMarkerAttr))
		// An activation time counts only with a signature for this uid.
		u.ActivationExpires, u.ActivatedAt = m.Expires, m.Activated(u.UID, c.d.markerKey)
	}
	u.Locked = directory.PasswordLocked(e.GetEqualFoldAttributeValues("userPassword"))
	return u
}

func (c *conn) parseMail(e *ldap.Entry) *directory.MailProfile {
	primary := e.GetEqualFoldAttributeValues(c.d.cfg.MailAttr)
	if c.d.cfg.MailAliasAttr == "" {
		if len(primary) == 0 {
			return nil
		}
		return &directory.MailProfile{Mail: primary[0], Aliases: primary[1:]}
	}
	aliases := e.GetEqualFoldAttributeValues(c.d.cfg.MailAliasAttr)
	if len(primary) == 0 && len(aliases) == 0 {
		return nil
	}
	m := &directory.MailProfile{Aliases: aliases}
	if len(primary) > 0 {
		m.Mail = primary[0]
	}
	return m
}

func (c *conn) CreateUser(_ context.Context, u directory.User, hashedPassword string) error {
	req := ldap.NewAddRequest(c.d.cfg.UserDN(u.UID), nil)
	classes := append([]string(nil), userClasses...)
	if u.POSIX != nil {
		classes = append(classes, posixClass)
	}
	classes = append(classes, c.d.cfg.UserExtraClasses...)
	req.Attribute("objectClass", classes)
	// When UserIDAttr is "cn" there is no separate uid attribute at all: the
	// RDN (built from u.UID via UserDN) must be one of cn's own values, and
	// the service layer already sets u.CN == u.UID in that mode, so the cn
	// write below covers it.
	if c.d.cfg.UserIDAttr != "cn" {
		req.Attribute("uid", []string{u.UID})
	}
	req.Attribute("cn", []string{u.CN})
	req.Attribute("sn", []string{u.SN})
	addIf(req, "givenName", u.GivenName)
	addIf(req, "displayName", u.DisplayName)
	req.Attribute("userPassword", []string{hashedPassword})
	if u.POSIX != nil {
		req.Attribute("uidNumber", []string{itoa(u.POSIX.UIDNumber)})
		req.Attribute("gidNumber", []string{itoa(u.POSIX.GIDNumber)})
		req.Attribute("homeDirectory", []string{u.POSIX.HomeDirectory})
		addIf(req, "loginShell", u.POSIX.LoginShell)
		addIf(req, "gecos", u.POSIX.Gecos)
	}
	c.addMail(req, u.Mail)
	for _, ua := range c.d.cfg.UserAttrs {
		addIf(req, ua.Attr, u.Extra[ua.Attr])
	}
	if c.d.cfg.ActivationMarkerEnabled() && !u.ActivationExpires.IsZero() {
		req.Attribute(c.d.cfg.ActivationMarkerAttr,
			[]string{directory.ActivationMarker(u.ActivationExpires)})
	}
	return mapErr(c.add(req))
}

// addMail appends mail attributes to an AddRequest.
func (c *conn) addMail(req *ldap.AddRequest, m *directory.MailProfile) {
	if m == nil {
		return
	}
	if c.d.cfg.MailAliasAttr == "" {
		vals := append([]string{}, m.Mail)
		vals = append(vals, m.Aliases...)
		vals = nonEmpty(vals)
		if len(vals) > 0 {
			req.Attribute(c.d.cfg.MailAttr, vals)
		}
		return
	}
	if m.Mail != "" {
		req.Attribute(c.d.cfg.MailAttr, []string{m.Mail})
	}
	if len(m.Aliases) > 0 {
		req.Attribute(c.d.cfg.MailAliasAttr, m.Aliases)
	}
}

func (c *conn) UpdateUser(ctx context.Context, u directory.User) error {
	cur, err := c.GetUser(ctx, u.UID)
	if err != nil {
		return err
	}
	m := ldap.NewModifyRequest(c.d.cfg.UserDN(u.UID), nil)
	m.Replace("cn", []string{u.CN})
	m.Replace("sn", []string{u.SN})
	m.Replace("givenName", nonEmpty([]string{u.GivenName}))
	m.Replace("displayName", nonEmpty([]string{u.DisplayName}))

	// POSIX profile toggle.
	switch {
	case u.POSIX != nil && cur.POSIX != nil:
		m.Replace("uidNumber", []string{itoa(u.POSIX.UIDNumber)})
		m.Replace("gidNumber", []string{itoa(u.POSIX.GIDNumber)})
		m.Replace("homeDirectory", []string{u.POSIX.HomeDirectory})
		m.Replace("loginShell", nonEmpty([]string{u.POSIX.LoginShell}))
		m.Replace("gecos", nonEmpty([]string{u.POSIX.Gecos}))
	case u.POSIX != nil && cur.POSIX == nil:
		m.Add("objectClass", []string{posixClass})
		m.Add("uidNumber", []string{itoa(u.POSIX.UIDNumber)})
		m.Add("gidNumber", []string{itoa(u.POSIX.GIDNumber)})
		m.Add("homeDirectory", []string{u.POSIX.HomeDirectory})
		addIfMod(m, "loginShell", u.POSIX.LoginShell)
		addIfMod(m, "gecos", u.POSIX.Gecos)
	case u.POSIX == nil && cur.POSIX != nil:
		m.Replace("uidNumber", nil)
		m.Replace("gidNumber", nil)
		m.Replace("homeDirectory", nil)
		m.Replace("loginShell", nil)
		m.Replace("gecos", nil)
		m.Delete("objectClass", []string{posixClass})
	}

	// Mail profile (no objectClass needed for the default "mail" attribute).
	c.modifyMail(m, u.Mail)

	// Extra attributes. Entries created before user_extra_classes was
	// configured may lack the auxiliary classes; add the missing ones so the
	// schema accepts the attributes.
	if len(c.d.cfg.UserAttrs) > 0 {
		if len(c.d.cfg.UserExtraClasses) > 0 {
			missing, err := c.missingExtraClasses(u.UID)
			if err != nil {
				return err
			}
			if len(missing) > 0 {
				m.Add("objectClass", missing)
			}
		}
		for _, ua := range c.d.cfg.UserAttrs {
			m.Replace(ua.Attr, nonEmpty([]string{u.Extra[ua.Attr]}))
		}
	}

	return mapErr(c.modify(m))
}

// missingExtraClasses returns the configured auxiliary classes the entry does
// not carry yet.
func (c *conn) missingExtraClasses(uid string) ([]string, error) {
	req := ldap.NewSearchRequest(
		c.d.cfg.UserDN(uid), ldap.ScopeBaseObject, ldap.NeverDerefAliases, 1, 0, false,
		"(objectClass=*)", []string{"objectClass"}, nil)
	res, err := c.search(req)
	if err != nil {
		return nil, mapErr(err)
	}
	if len(res.Entries) == 0 {
		return nil, directory.ErrNotFound
	}
	have := res.Entries[0].GetEqualFoldAttributeValues("objectClass")
	var missing []string
	for _, oc := range c.d.cfg.UserExtraClasses {
		if !hasValue(have, oc) {
			missing = append(missing, oc)
		}
	}
	return missing, nil
}

func (c *conn) modifyMail(m *ldap.ModifyRequest, mail *directory.MailProfile) {
	if c.d.cfg.MailAliasAttr == "" {
		var vals []string
		if mail != nil {
			vals = nonEmpty(append([]string{mail.Mail}, mail.Aliases...))
		}
		m.Replace(c.d.cfg.MailAttr, vals)
		return
	}
	var primary, aliases []string
	if mail != nil {
		primary = nonEmpty([]string{mail.Mail})
		aliases = mail.Aliases
	}
	m.Replace(c.d.cfg.MailAttr, primary)
	m.Replace(c.d.cfg.MailAliasAttr, aliases)
}

func (c *conn) SetPassword(_ context.Context, uid, hashedPassword string) error {
	// A password ends a pending activation. The marker goes in the same
	// modify, so the entry never says "pending" while holding a real password.
	return c.setPasswordAndMarker(uid, hashedPassword, func(m directory.Markers) ([]string, bool) {
		return m.WithoutPending(uid, c.d.markerKey), m.Pending
	})
}

func (c *conn) CompleteActivation(_ context.Context, uid, hashedPassword string, at time.Time) error {
	// Noted whether or not the entry said "pending": a link issued before
	// marking was configured is redeemed just the same.
	return c.setPasswordAndMarker(uid, hashedPassword, func(m directory.Markers) ([]string, bool) {
		return m.WithActivated(at, uid, c.d.markerKey), true
	})
}

// setPasswordAndMarker replaces userPassword and, in the same modify, rewrites
// the marker attribute to what rewrite returns for its current values (write
// reports whether there is anything to change).
//
// The password always wins over the marker. Not being able to look at the
// marker is no reason to refuse the password: an entry that is missing fails
// the modify just the same. And where the directory lets this identity write
// userPassword but not the marker attribute -- the "by self" rule for it is
// missing -- the password is set alone and the stale marker is left to the
// admin, who is told here what to fix.
func (c *conn) setPasswordAndMarker(uid, hashedPassword string, rewrite func(directory.Markers) (values []string, write bool)) error {
	dn := c.d.cfg.UserDN(uid)
	passwordOnly := func() error {
		m := ldap.NewModifyRequest(dn, nil)
		m.Replace("userPassword", []string{hashedPassword})
		return mapErr(c.modify(m))
	}
	if !c.d.cfg.ActivationMarkerEnabled() {
		return passwordOnly()
	}
	attr := c.d.cfg.ActivationMarkerAttr
	cur, err := c.markers(dn)
	if err != nil {
		if err := passwordOnly(); err != nil {
			return err
		}
		applog.Warnf("activation marker on %q not updated: reading %s as %q failed (%v); "+
			"users need read access to their own entry", dn, attr, c.dn, err)
		return nil
	}
	values, write := rewrite(cur)
	if !write {
		return passwordOnly()
	}
	m := ldap.NewModifyRequest(dn, nil)
	m.Replace("userPassword", []string{hashedPassword})
	m.Replace(attr, values)
	err = mapErr(c.modify(m))
	if !errors.Is(err, directory.ErrPermission) {
		return err
	}
	if err := passwordOnly(); err != nil {
		return err
	}
	applog.Warnf("activation marker on %q not updated: no write access to %s as %q; "+
		"grant users write access to their own %s (see README, \"Pending activations\")",
		dn, attr, c.dn, attr)
	return nil
}

func (c *conn) SetActivation(_ context.Context, uid, hashedPassword string, expires time.Time) error {
	dn := c.d.cfg.UserDN(uid)
	m := ldap.NewModifyRequest(dn, nil)
	m.Replace("userPassword", []string{hashedPassword})
	if c.d.cfg.ActivationMarkerEnabled() {
		cur, err := c.markers(dn)
		if err != nil {
			return err
		}
		m.Replace(c.d.cfg.ActivationMarkerAttr, cur.WithPending(expires))
	}
	return mapErr(c.modify(m))
}

// resignMarker follows a ModifyDN from oldUID to newUID: the note of an
// activation is signed for the uid and has to be signed for the new one, or
// the activation time is no longer shown. The rename itself is done by then,
// so a failure here is logged and not returned.
func (c *conn) resignMarker(oldUID, newUID string) {
	if !c.d.cfg.ActivationMarkerEnabled() {
		return
	}
	dn := c.d.cfg.UserDN(newUID)
	cur, err := c.markers(dn)
	if err == nil {
		values, changed := cur.Renamed(oldUID, newUID, c.d.markerKey)
		if !changed {
			return
		}
		m := ldap.NewModifyRequest(dn, nil)
		m.Replace(c.d.cfg.ActivationMarkerAttr, values)
		err = mapErr(c.modify(m))
	}
	if err != nil {
		applog.Warnf("activation marker on %q not signed for the new uid (renamed from %q): %v; "+
			"the activation time of this account is no longer shown", dn, oldUID, err)
	}
}

// markers reads the marker attribute of dn.
func (c *conn) markers(dn string) (directory.Markers, error) {
	attr := c.d.cfg.ActivationMarkerAttr
	req := ldap.NewSearchRequest(dn, ldap.ScopeBaseObject, ldap.NeverDerefAliases, 1, 0, false,
		"(objectClass=*)", []string{attr}, nil)
	res, err := c.search(req)
	if err != nil {
		return directory.Markers{}, mapErr(err)
	}
	if len(res.Entries) == 0 {
		return directory.Markers{}, directory.ErrNotFound
	}
	return directory.ParseMarkers(res.Entries[0].GetEqualFoldAttributeValues(attr)), nil
}

// SetLocked rewrites userPassword in place. The read needs the admin's
// connection: users have write access to their own userPassword only, and a
// search then returns no value.
func (c *conn) SetLocked(_ context.Context, uid string, locked bool) error {
	dn := c.d.cfg.UserDN(uid)
	req := ldap.NewSearchRequest(dn, ldap.ScopeBaseObject, ldap.NeverDerefAliases, 1, 0, false,
		"(objectClass=inetOrgPerson)", []string{"userPassword"}, nil)
	res, err := c.search(req)
	if err != nil {
		return mapErr(err)
	}
	if len(res.Entries) == 0 {
		return directory.ErrNotFound
	}
	cur := res.Entries[0].GetEqualFoldAttributeValues("userPassword")
	var next []string
	if locked {
		schemes := directory.LdapdLockSchemes
		if c.d.cfg.Directory == config.DirectoryOpenLDAP {
			schemes = directory.OpenLDAPLockSchemes
		}
		if next, err = directory.LockPassword(cur, schemes); err != nil {
			return err
		}
	} else {
		next = directory.UnlockPassword(cur)
	}
	if slices.Equal(cur, next) {
		return nil // already in that state
	}
	m := ldap.NewModifyRequest(dn, nil)
	m.Replace("userPassword", next)
	return mapErr(c.modify(m))
}

func (c *conn) SetAdminPassword(_ context.Context, hashedPassword string) error {
	m := ldap.NewModifyRequest(c.d.cfg.AdminBindDN(), nil)
	m.Replace("userPassword", []string{hashedPassword})
	return mapErr(c.modify(m))
}

func (c *conn) DeleteUser(ctx context.Context, uid string) error {
	if err := mapErr(c.del(c.d.cfg.UserDN(uid))); err != nil {
		return err
	}
	return c.removeFromAllGroups(ctx, uid)
}

func (c *conn) RenameUID(ctx context.Context, oldUID, newUID string) error {
	if c.d.cfg.Directory == config.DirectoryOpenLDAP {
		return c.renameModifyDN(ctx, oldUID, newUID)
	}
	return c.renameCopyDelete(ctx, oldUID, newUID)
}

// renameModifyDN renames via ModifyDN (OpenLDAP): atomic for the entry itself.
// memberUid values are plain uid strings, so the group fixup still follows.
func (c *conn) renameModifyDN(ctx context.Context, oldUID, newUID string) error {
	req := ldap.NewModifyDNRequest(c.d.cfg.UserDN(oldUID), c.d.cfg.UserRDN(newUID), true, "")
	if err := mapErr(c.modifyDN(req)); err != nil {
		return err
	}
	c.resignMarker(oldUID, newUID)
	groups, err := c.groupsWithMember(oldUID)
	if err != nil {
		return err
	}
	for _, g := range groups {
		_ = c.AddMember(ctx, g, newUID)
		_ = c.RemoveMember(ctx, g, oldUID)
	}
	return nil
}

func (c *conn) renameCopyDelete(ctx context.Context, oldUID, newUID string) error {
	// ldapd has no ModifyDN -> add-new, fixup memberUid, delete-old.
	src := ldap.NewSearchRequest(
		c.d.cfg.UserDN(oldUID), ldap.ScopeBaseObject, ldap.NeverDerefAliases, 1, 0, false,
		"(objectClass=inetOrgPerson)", withAttr(c.userSearchAttrs(), "userPassword"), nil)
	res, err := c.search(src)
	if err != nil {
		return mapErr(err)
	}
	if len(res.Entries) == 0 {
		return directory.ErrNotFound
	}
	e := res.Entries[0]

	add := ldap.NewAddRequest(c.d.cfg.UserDN(newUID), nil)
	for _, a := range e.Attributes {
		vals := a.Values
		if strings.EqualFold(a.Name, c.d.cfg.UserIDAttr) {
			vals = []string{newUID}
		}
		if c.d.cfg.ActivationMarkerEnabled() && strings.EqualFold(a.Name, c.d.cfg.ActivationMarkerAttr) {
			// The note of an activation is signed for the uid.
			if resigned, ok := directory.ParseMarkers(vals).Renamed(oldUID, newUID, c.d.markerKey); ok {
				vals = resigned
			}
		}
		add.Attribute(a.Name, vals)
	}
	if err := mapErr(c.add(add)); err != nil {
		return err
	}

	// Migrate supplementary memberships, then drop the old entry.
	groups, err := c.groupsWithMember(oldUID)
	if err != nil {
		return err
	}
	for _, g := range groups {
		_ = c.AddMember(ctx, g, newUID)
		_ = c.RemoveMember(ctx, g, oldUID)
	}
	return mapErr(c.del(c.d.cfg.UserDN(oldUID)))
}

func (c *conn) CreateBaseDN(_ context.Context) error {
	dn := c.d.cfg.BaseDN
	parsed, err := ldap.ParseDN(dn)
	if err != nil || len(parsed.RDNs) == 0 || len(parsed.RDNs[0].Attributes) == 0 {
		return fmt.Errorf("ldap: cannot parse base_dn %q", dn)
	}
	rdn := parsed.RDNs[0].Attributes[0]
	attr, val := strings.ToLower(rdn.Type), rdn.Value

	req := ldap.NewAddRequest(dn, nil)
	switch attr {
	case "dc":
		req.Attribute("objectClass", []string{"top", "dcObject", "organization"})
		req.Attribute("dc", []string{val})
		req.Attribute("o", []string{val})
	case "o":
		req.Attribute("objectClass", []string{"top", "organization"})
		req.Attribute("o", []string{val})
	case "ou":
		req.Attribute("objectClass", []string{"top", "organizationalUnit"})
		req.Attribute("ou", []string{val})
	default:
		return fmt.Errorf("ldap: cannot auto-create base entry %q (unsupported RDN type %q) -- create it manually", dn, attr)
	}
	return mapErr(c.add(req))
}

func (c *conn) CreateOU(_ context.Context, name string) error {
	dn := "ou=" + name + "," + c.d.cfg.BaseDN
	req := ldap.NewAddRequest(dn, nil)
	req.Attribute("objectClass", []string{"top", "organizationalUnit"})
	req.Attribute("ou", []string{name})
	return mapErr(c.add(req))
}

// --- groups ---

func (c *conn) ListGroups(_ context.Context) ([]directory.Group, error) {
	req := ldap.NewSearchRequest(
		c.d.cfg.GroupsDN(), ldap.ScopeSingleLevel, ldap.NeverDerefAliases, 0, 0, false,
		"(objectClass=posixGroup)", []string{"cn", "gidNumber", "memberUid"}, nil)
	res, err := c.search(req)
	if err != nil {
		return nil, mapErr(err)
	}
	out := make([]directory.Group, 0, len(res.Entries))
	for _, e := range res.Entries {
		out = append(out, *parseGroup(e))
	}
	return out, nil
}

func (c *conn) GetGroup(_ context.Context, cn string) (*directory.Group, error) {
	req := ldap.NewSearchRequest(
		c.d.cfg.GroupDN(cn), ldap.ScopeBaseObject, ldap.NeverDerefAliases, 1, 0, false,
		"(objectClass=posixGroup)", []string{"cn", "gidNumber", "memberUid"}, nil)
	res, err := c.search(req)
	if err != nil {
		return nil, mapErr(err)
	}
	if len(res.Entries) == 0 {
		return nil, directory.ErrNotFound
	}
	return parseGroup(res.Entries[0]), nil
}

func parseGroup(e *ldap.Entry) *directory.Group {
	return &directory.Group{
		CN:        e.GetEqualFoldAttributeValue("cn"),
		GIDNumber: atoi(e.GetEqualFoldAttributeValue("gidNumber")),
		MemberUID: e.GetEqualFoldAttributeValues("memberUid"),
	}
}

func (c *conn) CreateGroup(_ context.Context, g directory.Group) error {
	req := ldap.NewAddRequest(c.d.cfg.GroupDN(g.CN), nil)
	req.Attribute("objectClass", groupClasses)
	req.Attribute("cn", []string{g.CN})
	req.Attribute("gidNumber", []string{itoa(g.GIDNumber)})
	if len(g.MemberUID) > 0 {
		req.Attribute("memberUid", g.MemberUID)
	}
	return mapErr(c.add(req))
}

func (c *conn) DeleteGroup(_ context.Context, cn string) error {
	return mapErr(c.del(c.d.cfg.GroupDN(cn)))
}

func (c *conn) AddMember(_ context.Context, cn, uid string) error {
	m := ldap.NewModifyRequest(c.d.cfg.GroupDN(cn), nil)
	m.Add("memberUid", []string{uid})
	err := c.modify(m)
	if ldap.IsErrorWithCode(err, ldap.LDAPResultAttributeOrValueExists) {
		return nil // already a member
	}
	return mapErr(err)
}

func (c *conn) RemoveMember(_ context.Context, cn, uid string) error {
	m := ldap.NewModifyRequest(c.d.cfg.GroupDN(cn), nil)
	m.Delete("memberUid", []string{uid})
	err := c.modify(m)
	if ldap.IsErrorWithCode(err, ldap.LDAPResultNoSuchAttribute) {
		return nil // not a member
	}
	return mapErr(err)
}

func (c *conn) EffectiveGroups(ctx context.Context, uid string) ([]directory.Group, error) {
	u, err := c.GetUser(ctx, uid)
	if err != nil {
		return nil, err
	}
	filter := fmt.Sprintf("(&(objectClass=posixGroup)(memberUid=%s))", ldap.EscapeFilter(uid))
	if u.POSIX != nil {
		filter = fmt.Sprintf("(&(objectClass=posixGroup)(|(memberUid=%s)(gidNumber=%d)))",
			ldap.EscapeFilter(uid), u.POSIX.GIDNumber)
	}
	req := ldap.NewSearchRequest(
		c.d.cfg.GroupsDN(), ldap.ScopeSingleLevel, ldap.NeverDerefAliases, 0, 0, false,
		filter, []string{"cn", "gidNumber", "memberUid"}, nil)
	res, err := c.search(req)
	if err != nil {
		return nil, mapErr(err)
	}
	out := make([]directory.Group, 0, len(res.Entries))
	for _, e := range res.Entries {
		out = append(out, *parseGroup(e))
	}
	return out, nil
}

// groupsWithMember returns the cns of groups listing uid in memberUid.
func (c *conn) groupsWithMember(uid string) ([]string, error) {
	req := ldap.NewSearchRequest(
		c.d.cfg.GroupsDN(), ldap.ScopeSingleLevel, ldap.NeverDerefAliases, 0, 0, false,
		fmt.Sprintf("(&(objectClass=posixGroup)(memberUid=%s))", ldap.EscapeFilter(uid)),
		[]string{"cn"}, nil)
	res, err := c.search(req)
	if err != nil {
		return nil, mapErr(err)
	}
	var cns []string
	for _, e := range res.Entries {
		cns = append(cns, e.GetEqualFoldAttributeValue("cn"))
	}
	return cns, nil
}

func (c *conn) removeFromAllGroups(ctx context.Context, uid string) error {
	cns, err := c.groupsWithMember(uid)
	if err != nil {
		return err
	}
	for _, cn := range cns {
		if err := c.RemoveMember(ctx, cn, uid); err != nil {
			return err
		}
	}
	return nil
}

// --- id allocation ---

func (c *conn) AllocateUIDNumber(_ context.Context) (int, error) {
	used, err := c.collectNumbers(c.d.cfg.PeopleDN(), "(objectClass=posixAccount)", "uidNumber")
	if err != nil {
		return 0, err
	}
	return allocOrErr(c.d.cfg.UIDRange(), used)
}

func (c *conn) AllocateGIDNumber(_ context.Context) (int, error) {
	used, err := c.collectNumbers(c.d.cfg.GroupsDN(), "(objectClass=posixGroup)", "gidNumber")
	if err != nil {
		return 0, err
	}
	// Also avoid clashing with user primary gids.
	userGids, err := c.collectNumbers(c.d.cfg.PeopleDN(), "(objectClass=posixAccount)", "gidNumber")
	if err != nil {
		return 0, err
	}
	return allocOrErr(c.d.cfg.GIDRange(), append(used, userGids...))
}

func (c *conn) collectNumbers(base, filter, attr string) ([]int, error) {
	req := ldap.NewSearchRequest(
		base, ldap.ScopeSingleLevel, ldap.NeverDerefAliases, 0, 0, false,
		filter, []string{attr}, nil)
	res, err := c.search(req)
	if err != nil {
		return nil, mapErr(err)
	}
	var nums []int
	for _, e := range res.Entries {
		if v := e.GetEqualFoldAttributeValue(attr); v != "" {
			nums = append(nums, atoi(v))
		}
	}
	return nums, nil
}

func allocOrErr(r idalloc.Range, used []int) (int, error) {
	n, err := idalloc.NextFree(r, used)
	if err != nil {
		return 0, directory.ErrRangeExhausted
	}
	return n, nil
}

// --- small helpers ---

func atoi(s string) int { n, _ := strconv.Atoi(strings.TrimSpace(s)); return n }
func itoa(n int) string { return strconv.Itoa(n) }

// withAttr returns attrs with attr appended, unless it is in there already.
func withAttr(attrs []string, attr string) []string {
	if hasValue(attrs, attr) {
		return attrs
	}
	return append(attrs, attr)
}

func hasValue(vals []string, want string) bool {
	for _, v := range vals {
		if strings.EqualFold(v, want) {
			return true
		}
	}
	return false
}

func nonEmpty(in []string) []string {
	out := make([]string, 0, len(in))
	for _, v := range in {
		if v != "" {
			out = append(out, v)
		}
	}
	return out
}

func addIf(req *ldap.AddRequest, attr, val string) {
	if val != "" {
		req.Attribute(attr, []string{val})
	}
}

func addIfMod(m *ldap.ModifyRequest, attr, val string) {
	if val != "" {
		m.Add(attr, []string{val})
	}
}
