package config

import (
	"fmt"
	"net"
	"strconv"
	"time"

	"github.com/isnogudus/obsdconf"
)

// This file holds the grammar of weft.conf. The file is written in the style
// of OpenBSD daemons (httpd.conf, relayd.conf, ldapd.conf): one statement per
// line, keywords instead of punctuation, braces for blocks and lists, macros
// and include. Lexing, macros, include and error recovery come from obsdconf;
// the statements below fill the same Config the environment overrides and
// Validate work on.

// confKeywords are the words that start a statement. obsdconf keeps them from
// being used as macro names.
var confKeywords = []string{
	"activation", "attribute", "chroot", "cookie", "directory", "group",
	"listen", "log", "no", "password", "sandbox", "session", "test", "tls",
	"trusted", "user",
}

// maxConfDuration bounds the durations weft.conf accepts.
const maxConfDuration = 10 * 365 * 24 * time.Hour

type confParser struct {
	p   *obsdconf.Parser
	cfg *Config
}

// parseConf reads the statements of p into cfg, which holds the defaults.
func parseConf(p *obsdconf.Parser, cfg *Config) error {
	c := &confParser{p: p, cfg: cfg}
	return p.Parse(c.statement)
}

// unknown reports the current token as something that cannot start a
// statement of the given kind.
func (c *confParser) unknown(where string) bool {
	t := c.p.Tok()
	c.p.Errorf(t.Pos, "unknown %s %s", where, t)
	return false
}

// statement parses one top-level statement.
func (c *confParser) statement() bool {
	p, cfg := c.p, c.cfg
	var ok bool
	switch {
	case p.Accept("listen", "on"):
		return c.listen()
	case p.Accept("tls", "certificate"):
		cfg.TLSCertFile, ok = p.Text("certificate file")
	case p.Accept("tls", "key"):
		cfg.TLSKeyFile, ok = p.Text("key file")
	case p.Accept("session", "timeout"):
		ok = c.duration(&cfg.SessionTimeout)
	case p.Accept("no", "cookie", "secure"):
		cfg.CookieSecure, ok = false, true
	case p.Accept("cookie", "secure"):
		cfg.CookieSecure, ok = true, true
	case p.Accept("trusted", "proxies"):
		cfg.TrustedProxies = nil
		ok = c.textList("address or network", &cfg.TrustedProxies)

	case p.Accept("log", "to"):
		if cfg.Log, ok = p.Enum("log destination", "stderr", "syslog"); ok && p.Accept("tag") {
			cfg.SyslogTag, ok = p.Text("syslog tag")
		}
	case p.Accept("log", "level"):
		cfg.LogLevel, ok = p.Enum("log level", "debug", "info", "warn", "error")

	case p.Accept("no", "sandbox"):
		cfg.Sandbox, ok = false, true
	case p.Accept("sandbox"):
		cfg.Sandbox, ok = true, true
	case p.Accept("no", "chroot"):
		cfg.Chroot, ok = "", true
	case p.Accept("chroot"):
		cfg.Chroot, ok = p.Text("chroot directory")
	case p.Accept("no", "user"):
		cfg.User, ok = "", true
	case p.Accept("user"):
		cfg.User, ok = p.Text("user name")
	case p.Accept("group"):
		cfg.Group, ok = p.Text("group name")

	case p.Accept("directory"):
		ok = true
		if p.Tok().Kind != obsdconf.LBrace {
			cfg.LDAPURL, ok = p.Text("LDAP URL")
		}
		if ok && p.Tok().Kind == obsdconf.LBrace {
			ok = p.Block("directory", c.directoryStatement)
		}
	case p.Accept("password"):
		ok = p.Block("password", c.passwordStatement)
	case p.Accept("activation"):
		ok = p.Block("activation", c.activationStatement)
	case p.Accept("attribute"):
		return c.attribute()

	case p.Accept("no", "test", "users"):
		cfg.TestUserGenerator, ok = false, true
	case p.Accept("test", "users"):
		cfg.TestUserGenerator, ok = true, true
		if p.Tok().Kind == obsdconf.LBrace {
			ok = p.Block("test users", func() bool {
				if !p.Accept("mail", "domain") {
					return c.unknown("test users option")
				}
				var ok bool
				cfg.TestUserMailDomain, ok = p.Text("mail domain")
				return ok
			})
		}
	default:
		return c.unknown("statement")
	}
	return ok
}

// listen parses "listen on ADDRESS [port N]" into ListenAddr. ADDRESS is an
// IP address, a host name or "*" for every address.
func (c *confParser) listen() bool {
	p := c.p
	host, ok := p.Text("listen address")
	if !ok {
		return false
	}
	if host == "*" {
		host = ""
	}
	port := uint16(8080)
	if p.Accept("port") {
		if port, ok = p.Port(); !ok {
			return false
		}
	}
	c.cfg.ListenAddr = net.JoinHostPort(host, strconv.Itoa(int(port)))
	return true
}

// directoryStatement parses one statement of the directory block.
func (c *confParser) directoryStatement() bool {
	p, cfg := c.p, c.cfg
	var ok bool
	switch {
	case p.Accept("type"):
		cfg.Directory, ok = p.Enum("directory type", DirectoryLdapd, DirectoryOpenLDAP)
	case p.Accept("base"):
		cfg.BaseDN, ok = p.Text("base DN")
	case p.Accept("naming", "attribute"):
		cfg.UserIDAttr, ok = p.Enum("naming attribute", "uid", "cn")

	case p.Accept("no", "tls", "verify"):
		cfg.InsecureSkipVerify, ok = true, true
	case p.Accept("tls", "verify"):
		cfg.InsecureSkipVerify, ok = false, true
	case p.Accept("tls"):
		var mode string
		mode, ok = p.Enum("TLS mode", string(TLSLDAPS), string(TLSStartTLS), string(TLSPlain))
		cfg.TLSMode = TLSMode(mode)
	case p.Accept("ca", "file"):
		cfg.CACertFile, ok = p.Text("CA certificate file")
	case p.Accept("no", "plain", "bind"):
		cfg.AllowPlainBind, ok = false, true
	case p.Accept("plain", "bind"):
		cfg.AllowPlainBind, ok = true, true

	case p.Accept("admin", "uid"):
		cfg.AdminUID, ok = p.Text("admin uid")
	case p.Accept("admin", "dn"):
		cfg.AdminDN, ok = p.Text("admin DN")
	case p.Accept("no", "admin", "login"):
		cfg.AllowAdmin, ok = false, true
	case p.Accept("admin", "login"):
		cfg.AllowAdmin, ok = true, true
	case p.Accept("no", "admin", "password", "change"):
		cfg.AdminCanChangeOwnPassword, ok = false, true
	case p.Accept("admin", "password", "change"):
		cfg.AdminCanChangeOwnPassword, ok = true, true

	case p.Accept("people", "ou"):
		cfg.PeopleOU, ok = p.Text("people OU")
	case p.Accept("groups", "ou"):
		cfg.GroupsOU, ok = p.Text("groups OU")
	case p.Accept("primary", "group"):
		cfg.PrimaryGroup, ok = p.Text("primary group")
	case p.Accept("uid", "range"):
		ok = c.idRange(&cfg.UIDMin, &cfg.UIDMax)
	case p.Accept("gid", "range"):
		ok = c.idRange(&cfg.GIDMin, &cfg.GIDMax)
	case p.Accept("home"):
		cfg.HomeTemplate, ok = p.Text("home directory template")
	case p.Accept("shell"):
		cfg.DefaultShell, ok = p.Text("login shell")

	case p.Accept("mail", "alias", "attribute"):
		cfg.MailAliasAttr, ok = p.Text("mail alias attribute")
	case p.Accept("mail", "attribute"):
		cfg.MailAttr, ok = p.Text("mail attribute")
	case p.Accept("extra", "classes"):
		cfg.UserExtraClasses = nil
		ok = c.textList("objectClass", &cfg.UserExtraClasses)
	default:
		return c.unknown("directory option")
	}
	return ok
}

// passwordStatement parses one statement of the password block.
func (c *confParser) passwordStatement() bool {
	p, cfg := c.p, c.cfg
	switch {
	case p.Accept("bcrypt", "cost"):
		return c.number(&cfg.BcryptCost, 1, 31)
	case p.Accept("max", "length"):
		return c.number(&cfg.MaxPasswordLength, 1, 1<<20)
	}
	return c.unknown("password option")
}

// activationStatement parses one statement of the activation block.
func (c *confParser) activationStatement() bool {
	p, cfg := c.p, c.cfg
	var ok bool
	switch {
	case p.Accept("secret"):
		cfg.ActivationSecret, ok = p.Text("activation secret")
	case p.Accept("link", "ttl"):
		ok = c.duration(&cfg.ActivationLinkTTL)
	case p.Accept("marker", "attribute"):
		cfg.ActivationMarkerAttr, ok = p.Text("marker attribute")
	default:
		return c.unknown("activation option")
	}
	return ok
}

// attribute parses an extra user attribute. Without options it fits on one
// line; with options it takes a block:
//
//	attribute title label de "Dienstfunktion" en "Title" required
//
//	attribute destinationIndicator {
//		label de "Externe Sichtbarkeit" en "External visibility"
//		default ShowEverywhere
//		option ShowEverywhere label de "Überall sichtbar" en "Visible everywhere"
//		option HideExternally label de "Nur lokal" en "Local only"
//	}
func (c *confParser) attribute() bool {
	p := c.p
	name, ok := p.Text("attribute name")
	if !ok {
		return false
	}
	a := UserAttr{Attr: name}
	setting := func() bool {
		switch {
		case p.Accept("label"):
			return c.labels(&a.LabelDE, &a.LabelEN)
		case p.Accept("required"):
			a.Required = true
			return true
		case p.Accept("default"):
			var ok bool
			a.Default, ok = p.Text("default value")
			return ok
		}
		return c.unknown("attribute setting")
	}
	if p.Tok().Kind == obsdconf.LBrace {
		ok = p.Block("attribute", func() bool {
			if p.Accept("option") {
				return c.option(&a)
			}
			return setting()
		})
	} else {
		for ok && !c.atEnd() {
			ok = setting()
		}
	}
	if ok {
		c.cfg.UserAttrs = append(c.cfg.UserAttrs, a)
	}
	return ok
}

// option parses "VALUE [label ...]" after the option keyword. The value ""
// stands for "no attribute": choosing it clears the attribute.
func (c *confParser) option(a *UserAttr) bool {
	p := c.p
	var o UserAttrOption
	if t := p.Tok(); t.Kind == obsdconf.String && t.Text == "" {
		p.Next()
	} else {
		var ok bool
		if o.Value, ok = p.Text("option value"); !ok {
			return false
		}
	}
	if p.Accept("label") && !c.labels(&o.LabelDE, &o.LabelEN) {
		return false
	}
	a.Options = append(a.Options, o)
	return true
}

// labels parses the languages after the label keyword: de "..." and en "...",
// in either order, at least one of them.
func (c *confParser) labels(de, en *string) bool {
	p := c.p
	for n := 0; ; n++ {
		var dst *string
		switch {
		case p.Accept("de"):
			dst = de
		case p.Accept("en"):
			dst = en
		default:
			if n == 0 {
				return p.Expected(`label language "de" or "en"`)
			}
			return true
		}
		var ok bool
		if *dst, ok = p.Text("label"); !ok {
			return false
		}
	}
}

// atEnd reports whether the current token ends the statement.
func (c *confParser) atEnd() bool {
	switch c.p.Tok().Kind {
	case obsdconf.Newline, obsdconf.EOF, obsdconf.RBrace:
		return true
	}
	return false
}

func (c *confParser) duration(dst *Duration) bool {
	d, ok := c.p.Duration(time.Second, maxConfDuration)
	if ok {
		*dst = Duration(d)
	}
	return ok
}

func (c *confParser) number(dst *int, min, max uint64) bool {
	n, ok := c.p.Number(min, max)
	if ok {
		*dst = int(n)
	}
	return ok
}

// idRange parses "MIN MAX" of a uid or gid range.
func (c *confParser) idRange(min, max *int) bool {
	return c.number(min, 0, 1<<31-1) && c.number(max, 0, 1<<31-1)
}

// textList parses a single value or a brace-enclosed list of values.
func (c *confParser) textList(what string, dst *[]string) bool {
	return c.p.List(func() bool {
		s, ok := c.p.Text(what)
		if ok {
			*dst = append(*dst, s)
		}
		return ok
	})
}

// parseConfFile reads the configuration file at path over the defaults. With
// secret set, every file read must pass the ownership and mode check of
// OpenBSD's check_file_secrecy(). It also returns the macros the file
// defines but never uses, which are often typing errors.
func parseConfFile(path string, secret bool) (Config, []string, error) {
	cfg := Default()
	p, err := obsdconf.NewFile(path, obsdconf.Options{Keywords: confKeywords, Secret: secret})
	if err != nil {
		return cfg, nil, err
	}
	if err := parseConf(p, &cfg); err != nil {
		return cfg, nil, err
	}
	var unused []string
	for _, m := range p.UnusedMacros() {
		unused = append(unused, fmt.Sprintf("%s: macro %q is defined but not used", m.Pos, m.Name))
	}
	return cfg, unused, nil
}
