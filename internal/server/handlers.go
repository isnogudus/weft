package server

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"weft/internal/applog"
	"weft/internal/directory"
	"weft/internal/password"
	"weft/internal/service"
)

// withConn binds to the directory as the current session and runs fn with the
// connection, closing it afterwards.
func (s *Server) withConn(w http.ResponseWriter, r *http.Request, fn func(c directory.Conn)) {
	sess := sessionFromCtx(r.Context())
	c, err := sess.connect(r.Context(), s.dir)
	if err != nil {
		writeDirError(w, err)
		return
	}
	defer c.Close()
	fn(c)
}

// --- auth / session ---

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r, s.proxies)
	if !s.login.allow(ip) {
		writeError(w, http.StatusTooManyRequests, "too many attempts, please try again later")
		return
	}
	var req loginReq
	if err := readJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if req.Username == "" || req.Password == "" {
		writeError(w, http.StatusBadRequest, "username and password required")
		return
	}

	isAdmin := s.cfg.IsAdminUID(req.Username)
	if isAdmin && !s.cfg.AllowAdmin {
		writeError(w, http.StatusForbidden, "admin login is disabled")
		return
	}
	var (
		c   directory.Conn
		err error
	)
	if isAdmin {
		c, err = s.dir.BindAdmin(r.Context(), req.Password)
	} else {
		c, err = s.dir.BindUser(r.Context(), req.Username, req.Password)
	}
	if err != nil {
		if errors.Is(err, directory.ErrInvalidCredentials) {
			writeError(w, http.StatusUnauthorized, "invalid credentials")
			return
		}
		writeDirError(w, err)
		return
	}
	// Ask the same connection whether the base structure exists -- the only
	// moment weft holds credentials for a read. A non-admin cannot be missing
	// it: their own entry lives under the people OU, so a successful user bind
	// proves the directory is provisioned.
	needsSetup := false
	if isAdmin {
		ok, perr := c.Provisioned(r.Context())
		if perr != nil {
			// Don't block the login on a failed probe; the app itself will
			// report the real error on the first operation.
			applog.Warnf("login: provisioned check failed: %v", perr)
		}
		needsSetup = perr == nil && !ok
	}
	c.Close() // login only verifies; per-request binds happen later

	s.login.reset(ip)
	sess, err := s.sessions.create(req.Username, req.Password, isAdmin)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not create session")
		return
	}
	sess.needsSetup = needsSetup
	s.setSessionCookie(w, sess)
	writeJSON(w, http.StatusOK, meDTO{UID: sess.uid, IsAdmin: sess.isAdmin, CSRF: sess.csrf, NeedsSetup: sess.needsSetup})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if ck, err := r.Cookie(sessionCookie); err == nil {
		s.sessions.destroy(ck.Value)
	}
	s.clearSessionCookie(w)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	sess := sessionFromCtx(r.Context())
	writeJSON(w, http.StatusOK, meDTO{
		UID: sess.uid, IsAdmin: sess.isAdmin, CSRF: sess.csrf, NeedsSetup: sess.needsSetup,
	})
}

// handleMeProfile returns the logged-in user's own directory entry. Works for
// non-admins (ldapd lets a user read its own entry); the admin is synthetic and
// has no entry, so it returns an empty profile.
func (s *Server) handleMeProfile(w http.ResponseWriter, r *http.Request) {
	sess := sessionFromCtx(r.Context())
	if sess.isAdmin {
		writeJSON(w, http.StatusOK, userDTO{UID: sess.uid})
		return
	}
	s.withConn(w, r, func(c directory.Conn) {
		u, err := c.GetUser(r.Context(), sess.uid)
		if err != nil {
			writeDirError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, toUserDTO(u))
	})
}

// handleMeGroups returns the logged-in user's own effective groups. The admin
// is synthetic and has none.
func (s *Server) handleMeGroups(w http.ResponseWriter, r *http.Request) {
	sess := sessionFromCtx(r.Context())
	if sess.isAdmin {
		writeJSON(w, http.StatusOK, []groupDTO{})
		return
	}
	s.withConn(w, r, func(c directory.Conn) {
		gs, err := c.EffectiveGroups(r.Context(), sess.uid)
		if err != nil {
			writeDirError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, toGroupDTOs(gs))
	})
}

func (s *Server) handleMeta(w http.ResponseWriter, r *http.Request) {
	c := s.cfg
	attrs := make([]userAttrDTO, 0, len(c.UserAttrs))
	for _, a := range c.UserAttrs {
		var opts []userAttrOptionDTO
		if len(a.Options) > 0 {
			opts = make([]userAttrOptionDTO, len(a.Options))
			for i, o := range a.Options {
				opts[i] = userAttrOptionDTO{Value: o.Value, LabelDE: o.Label("de"), LabelEN: o.Label("en")}
			}
		}
		attrs = append(attrs, userAttrDTO{
			Attr: a.Attr, LabelDE: a.Label("de"), LabelEN: a.Label("en"), Required: a.Required, Default: a.Default, Options: opts,
		})
	}
	testMailDomain := ""
	if c.TestUserGenerator {
		testMailDomain = c.TestUserMailDomain
	}
	writeJSON(w, http.StatusOK, metaDTO{
		BaseDN: c.BaseDN, UserIDAttr: c.UserIDAttr, PeopleOU: c.PeopleOU, GroupsOU: c.GroupsOU,
		PrimaryGroup: c.PrimaryGroup, DefaultShell: c.DefaultShell, HomeTemplate: c.HomeTemplate,
		UIDMin: c.UIDMin, UIDMax: c.UIDMax, GIDMin: c.GIDMin, GIDMax: c.GIDMax,
		MaxPwdLength: c.MaxPasswordLength, MailAttr: c.MailAttr, MailAliasAttr: c.MailAliasAttr,
		SessionTimeoutSeconds:     int(c.SessionTimeout.D().Seconds()),
		UserAttrs:                 attrs,
		TestUserGenerator:         c.TestUserGenerator,
		TestUserMailDomain:        testMailDomain,
		AdminCanChangeOwnPassword: c.AdminCanChangeOwnPassword,
		ActivationEnabled:         c.ActivationEnabled(),
		ActivationLinkTTLSeconds:  int(c.ActivationLinkTTL.D().Seconds()),
		ActivationMarker:          c.ActivationMarkerEnabled(),
	})
}

// rootPWMsg answers an admin password change that weft cannot carry out: the
// admin DN is the server's rootdn, whose password is configuration, not data.
const rootPWMsg = "the admin password is the directory server's rootpw and is changed in its configuration (ldapd.conf rootpw / olcRootPW)"

// unverifiedPWMsg answers an admin password change that was written but could
// not be verified because the directory failed during the check.
const unverifiedPWMsg = "password written but not confirmed (directory error) -- log in again to check which password is in effect"

func (s *Server) handleChangeOwnPassword(w http.ResponseWriter, r *http.Request) {
	sess := sessionFromCtx(r.Context())
	if sess.isAdmin && !s.cfg.AdminCanChangeOwnPassword {
		writeError(w, http.StatusForbidden, "the admin password cannot be changed in weft (admin_can_change_own_password = false)")
		return
	}
	var req passwordReq
	if err := readJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if req.NewPassword == "" {
		writeError(w, http.StatusBadRequest, "new password required")
		return
	}
	// Verify the current password by re-binding, to defend against a hijacked
	// session changing the password.
	var (
		check directory.Conn
		err   error
	)
	if sess.isAdmin {
		check, err = s.dir.BindAdmin(r.Context(), req.OldPassword)
	} else {
		check, err = s.dir.BindUser(r.Context(), sess.uid, req.OldPassword)
	}
	if err != nil {
		writeError(w, http.StatusUnauthorized, "current password is incorrect")
		return
	}
	check.Close()

	s.withConn(w, r, func(c directory.Conn) {
		// The admin's uid is only the login name; its entry is admin_dn, not
		// UserDN(uid). A synthetic rootdn has no entry at all -- its password
		// lives in the server's configuration and cannot be changed here.
		var err error
		if sess.isAdmin {
			err = s.svc.SetAdminPassword(r.Context(), c, req.NewPassword)
			if errors.Is(err, directory.ErrNotFound) {
				writeError(w, http.StatusConflict, rootPWMsg)
				return
			}
			// A rootdn that also exists as an entry (osixia/openldap creates
			// one) still binds against rootpw/olcRootPW, not the entry's
			// userPassword. Only report success if the new password binds.
			if err == nil {
				check, berr := s.dir.BindAdmin(r.Context(), req.NewPassword)
				switch {
				case berr == nil:
					check.Close()
				case errors.Is(berr, directory.ErrInvalidCredentials):
					// Set the entry to the password BindAdmin accepted above. For
					// a rootdn that is rootpw/olcRootPW, which need not be what
					// the entry held before; weft never reads password hashes
					// back, so this re-hashes the plaintext (bcrypt) rather than
					// restoring the old value.
					if rerr := s.svc.SetAdminPassword(r.Context(), c, req.OldPassword); rerr != nil {
						applog.Warnf("admin password: resetting the entry to the bind password failed: %v", rerr)
					}
					writeError(w, http.StatusConflict, rootPWMsg)
					return
				default:
					// The directory failed for another reason (unreachable,
					// timeout). The write went through, so a rollback would
					// undo a change that may well be in effect; report the
					// uncertainty instead. The session keeps the old password.
					applog.Warnf("admin password: written, but the verification bind failed: %v", berr)
					writeError(w, http.StatusBadGateway, unverifiedPWMsg)
					return
				}
			}
		} else {
			err = s.svc.SetPassword(r.Context(), c, sess.uid, req.NewPassword)
		}
		if err != nil {
			handleServiceError(w, err)
			return
		}
		// Keep the session usable with the new credentials.
		sess.password = req.NewPassword
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})
}

// --- health ---

// handleHealth is the liveness/readiness probe for supervisors, container
// runtimes and monitoring: 200 while the directory server answers, 503 while it
// does not, so a poller can act on the status code alone. The body says no more
// than that -- no admin DN, no LDAP address, no error text, since this endpoint
// is unauthenticated; the reason is logged server-side instead.
func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	if err := s.directoryUp(r.Context()); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, healthDTO{Status: "down", LDAP: "down"})
		return
	}
	writeJSON(w, http.StatusOK, healthDTO{Status: "ok", LDAP: "up"})
}

// directoryUp probes the directory server, reusing a recent result for
// healthTTL. Probes are polls: a container health check runs every few seconds
// and the SPA calls /setup/status on every page load, so without the cache each
// one would open its own LDAP connection. The lock is held across the dial on
// purpose -- concurrent probes then coalesce into the one connection instead of
// stampeding a server that may already be struggling.
func (s *Server) directoryUp(ctx context.Context) error {
	s.healthMu.Lock()
	defer s.healthMu.Unlock()
	if !s.healthAt.IsZero() && time.Since(s.healthAt) < s.healthTTL {
		return s.healthErr
	}
	err := s.dir.Ping(ctx)
	s.healthAt, s.healthErr = time.Now(), err
	if err != nil {
		applog.Warnf("health: directory unreachable: %v", err)
	}
	return err
}

// --- setup ---

// handleSetupStatus answers the SPA's first request: is the directory server
// reachable at all, and under which identity does the admin bind? Whether the
// base structure exists is deliberately NOT answered here -- that needs a read,
// and an unauthenticated read is at the mercy of the server's ACLs (OpenLDAP
// commonly denies anonymous access, which used to make weft mistake a
// provisioned directory for a fresh one). The provisioned check happens after
// login, over the bound connection; see handleLogin.
func (s *Server) handleSetupStatus(w http.ResponseWriter, r *http.Request) {
	reachable := s.directoryUp(r.Context()) == nil
	writeJSON(w, http.StatusOK, setupStatusDTO{
		Reachable: reachable,
		AdminUID:  s.cfg.AdminUID,
		AdminDN:   s.cfg.AdminBindDN(),
		Version:   s.version,
	})
}

// handleBootstrap creates the base structure. It runs on the admin session's
// own connection -- no password is asked for a second time, and there is no
// unauthenticated endpoint that would tell an anonymous caller whether a
// guessed rootpw is correct.
func (s *Server) handleBootstrap(w http.ResponseWriter, r *http.Request) {
	sess := sessionFromCtx(r.Context())
	s.withConn(w, r, func(c directory.Conn) {
		if err := s.svc.Bootstrap(r.Context(), c); err != nil {
			handleServiceError(w, err)
			return
		}
		sess.needsSetup = false
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})
}

// --- users ---

// defaultUserPageSize / maxUserPageSize / minUserPageSize bound the "pageSize"
// query param on GET /users.
const (
	defaultUserPageSize = 25
	minUserPageSize     = 1
	maxUserPageSize     = 200
)

func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request) {
	term := r.URL.Query().Get("q")
	page := queryInt(r, "page", 1, 1, 1<<30)
	pageSize := queryInt(r, "pageSize", defaultUserPageSize, minUserPageSize, maxUserPageSize)
	// pending=1 narrows the list to users whose activation link is outstanding,
	// expired ones included -- the answer to "who has not activated yet";
	// pending=expired to those whose link has run out. Without a marker in the
	// directory nobody is known to be pending. locked=1 narrows it to locked
	// accounts.
	pending := r.URL.Query().Get("pending")
	lockedOnly := r.URL.Query().Get("locked") == "1"
	// all=1 hands out every match in one answer. Each request costs a bind and
	// a search over all users whatever page it asks for, so a client that
	// needs the whole list -- the import wizard checking for collisions --
	// must not page through it: that multiplies the cost by the page count.
	all := r.URL.Query().Get("all") == "1"
	s.withConn(w, r, func(c directory.Conn) {
		// LDAP has no offset-based pagination (see ldapclient.ListUsers): the
		// full (term-filtered) result set is fetched and sorted server-side as
		// today, and only the requested page is serialised to the client.
		us, err := c.ListUsers(r.Context(), term)
		if err != nil {
			writeDirError(w, err)
			return
		}
		// The counts describe everything the search term matches, whatever
		// status filter the page itself is narrowed by.
		now := time.Now()
		expired := func(u directory.User) bool {
			return !u.ActivationExpires.IsZero() && !now.Before(u.ActivationExpires)
		}
		var counts userCountsDTO
		for _, u := range us {
			if !u.ActivationExpires.IsZero() {
				counts.Pending++
			}
			if expired(u) {
				counts.Expired++
			}
			if u.Locked {
				counts.Locked++
			}
		}
		us = slices.DeleteFunc(us, func(u directory.User) bool {
			switch {
			case pending == "1" && u.ActivationExpires.IsZero():
				return true
			case pending == "expired" && !expired(u):
				return true
			case lockedOnly && !u.Locked:
				return true
			}
			return false
		})
		total := len(us)
		if all {
			page, pageSize = 1, max(total, 1)
		}
		start := (page - 1) * pageSize
		if start > total {
			start = total
		}
		end := start + pageSize
		if end > total {
			end = total
		}
		writeJSON(w, http.StatusOK, userListDTO{
			Users: toUserDTOs(us[start:end]), Total: total, Page: page, PageSize: pageSize,
			Counts: counts,
		})
	})
}

// queryInt parses an integer query param, clamped to [min, max]; an absent or
// invalid value falls back to def.
func queryInt(r *http.Request, key string, def, min, max int) int {
	v := r.URL.Query().Get(key)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	if n < min {
		return min
	}
	if n > max {
		return max
	}
	return n
}

func (s *Server) handleGetUser(w http.ResponseWriter, r *http.Request) {
	uid := chi.URLParam(r, "uid")
	s.withConn(w, r, func(c directory.Conn) {
		u, err := c.GetUser(r.Context(), uid)
		if err != nil {
			writeDirError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, toUserDTO(u))
	})
}

func (s *Server) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	var req createUserReq
	if err := readJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	s.withConn(w, r, func(c directory.Conn) {
		u, issued, err := s.svc.CreateUser(r.Context(), c, req.toNewUser())
		if err != nil {
			handleServiceError(w, err)
			return
		}
		if issued.Activation != nil {
			applog.Infof("activation: link issued for new user %q, expires %s",
				u.UID, issued.Activation.Expires.UTC().Format(time.RFC3339))
		}
		noStore(w)
		writeJSON(w, http.StatusCreated, createdUserDTO{
			userDTO:    toUserDTO(u),
			Activation: toActivationDTO(issued.Activation),
			Password:   issued.Password,
		})
	})
}

func (s *Server) handleUpdateUser(w http.ResponseWriter, r *http.Request) {
	uid := chi.URLParam(r, "uid")
	var req updateUserReq
	if err := readJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	s.withConn(w, r, func(c directory.Conn) {
		u, err := s.svc.UpdateUser(r.Context(), c, service.NewUser{
			UID: uid, CN: req.CN, SN: req.SN,
			GivenName: req.GivenName, DisplayName: req.DisplayName,
			POSIX: req.POSIX.toInput(), Mail: req.Mail.toProfile(),
			Extra: req.Extra,
		})
		if err != nil {
			handleServiceError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, toUserDTO(u))
	})
}

func (s *Server) handleDeleteUser(w http.ResponseWriter, r *http.Request) {
	uid := chi.URLParam(r, "uid")
	s.withConn(w, r, func(c directory.Conn) {
		if err := c.DeleteUser(r.Context(), uid); err != nil {
			writeDirError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})
}

func (s *Server) handleResetPassword(w http.ResponseWriter, r *http.Request) {
	uid := chi.URLParam(r, "uid")
	var req passwordReq
	if err := readJSON(w, r, &req); err != nil || req.NewPassword == "" {
		writeError(w, http.StatusBadRequest, "new password required")
		return
	}
	s.withConn(w, r, func(c directory.Conn) {
		if err := s.svc.SetPassword(r.Context(), c, uid, req.NewPassword); err != nil {
			handleServiceError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})
}

// --- activation links ---

// The activation answers are fixed strings: one for everything that makes a
// link unusable (so the endpoint does not tell which uids exist), one for
// expiry (decided from the token alone), one for the feature being off.
const activationInvalidMsg = "activation link is invalid or has already been used"
const activationExpiredMsg = "activation link has expired"
const activationDisabledMsg = "activation links are not enabled on this server"

// activationRefusedMsg answers a good link the directory would not let its
// user redeem: the account may not write its own userPassword.
const activationRefusedMsg = "the directory did not allow this account to set its password"

// handleActivate redeems an activation link: it binds as the user with the
// password derived from the token, sets a generated password and returns it --
// the only time that password is shown. It is public on purpose and looks at
// neither the session cookie nor the CSRF header. The link itself has done
// nothing by being opened: the SPA sends this request on a click, so mail
// scanners and link previews that fetch the URL cannot use it up.
func (s *Server) handleActivate(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.ActivationEnabled() {
		writeError(w, http.StatusNotFound, activationDisabledMsg)
		return
	}
	ip := clientIP(r, s.proxies)
	if !s.activate.allow(ip) {
		writeError(w, http.StatusTooManyRequests, "too many attempts, please try again later")
		return
	}
	var req activateReq
	if err := readJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	pw, err := s.svc.Activate(r.Context(), s.dir, req.UID, req.Token)
	switch {
	case err == nil:
	case errors.Is(err, service.ErrActivationInvalid):
		writeError(w, http.StatusUnauthorized, activationInvalidMsg)
		return
	case errors.Is(err, service.ErrActivationExpired):
		writeError(w, http.StatusGone, activationExpiredMsg)
		return
	case errors.Is(err, directory.ErrPermission):
		// The link was good -- the bind as the user succeeded -- and then the
		// directory refused that user the write to their own userPassword.
		// Nothing changed, so the link still works once the rule is there.
		applog.Warnf("activation: uid %q: the directory refused the account the write to its own userPassword; "+
			"users need write access to their own userPassword (see README, \"Authorization model\"). "+
			"The link was not used up", req.UID)
		writeError(w, http.StatusForbidden, activationRefusedMsg)
		return
	default:
		// The bind succeeded or never got that far; either way this is the
		// directory failing, not the link.
		applog.Warnf("activation: uid %q: %v", req.UID, err)
		writeDirError(w, err)
		return
	}
	s.activate.reset(ip)
	applog.Infof("activation: uid %q activated", req.UID)
	noStore(w)
	writeJSON(w, http.StatusOK, activatedDTO{UID: req.UID, Password: pw})
}

// handleIssueActivation puts an existing user back into the pending state and
// returns a new link's token. The user's current password, or a previous link,
// stops working with this call -- that is what makes it the answer to both a
// forgotten password and an expired link.
func (s *Server) handleIssueActivation(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.ActivationEnabled() {
		writeError(w, http.StatusNotFound, activationDisabledMsg)
		return
	}
	uid := chi.URLParam(r, "uid")
	s.withConn(w, r, func(c directory.Conn) {
		act, err := s.svc.IssueActivation(r.Context(), c, uid)
		if err != nil {
			handleServiceError(w, err)
			return
		}
		applog.Infof("activation: link issued for %q, expires %s", uid, act.Expires.UTC().Format(time.RFC3339))
		noStore(w)
		writeJSON(w, http.StatusOK, toActivationDTO(act))
	})
}

// handleSuggestPassword returns one generated password for the admin UI's
// "suggest" buttons. Nothing is written; the admin still submits it.
func (s *Server) handleSuggestPassword(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	writeJSON(w, http.StatusOK, suggestedPasswordDTO{Password: password.Generate()})
}

func (s *Server) handleRenameUser(w http.ResponseWriter, r *http.Request) {
	oldUID := chi.URLParam(r, "uid")
	var req struct {
		NewUID string `json:"newUid"`
	}
	if err := readJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if !service.ValidName(req.NewUID) {
		writeError(w, http.StatusBadRequest, "invalid uid")
		return
	}
	s.withConn(w, r, func(c directory.Conn) {
		act, err := s.svc.RenameUser(r.Context(), c, oldUID, req.NewUID)
		switch {
		case err == nil:
		case errors.Is(err, service.ErrAdminEntry):
			writeError(w, http.StatusForbidden, adminEntryMsg)
			return
		case errors.Is(err, service.ErrAdminUIDTaken):
			writeError(w, http.StatusConflict, adminUIDTakenMsg)
			return
		case errors.Is(err, service.ErrRenamedWithoutLink):
			// The rename is done and cannot be reported as failed; say what
			// is left to do instead.
			applog.Warnf("rename %q -> %q: %v", oldUID, req.NewUID, err)
			writeJSON(w, http.StatusOK, renamedUserDTO{OK: true, ActivationLost: true})
			return
		default:
			writeDirError(w, err)
			return
		}
		if act != nil {
			applog.Infof("activation: link reissued for %q (renamed from %q), expires %s",
				req.NewUID, oldUID, act.Expires.UTC().Format(time.RFC3339))
			noStore(w)
		}
		writeJSON(w, http.StatusOK, renamedUserDTO{OK: true, Activation: toActivationDTO(act)})
	})
}

// --- account lock ---

// Fixed answers for what stands in the way of a rename or a lock.
const adminEntryMsg = "the admin account cannot be renamed or locked"
const adminUIDTakenMsg = "the admin uid cannot be given to another user"
const noPasswordMsg = "this account has no password, so there is nothing to lock"
const passwordFormatMsg = "the password of this account is stored in a format weft cannot lock"

// handleLockUser and handleUnlockUser switch an account off and on again
// without touching what its password is: a locked account cannot bind anywhere,
// and unlocking makes the password from before the lock work again.
func (s *Server) handleLockUser(w http.ResponseWriter, r *http.Request) {
	s.setLocked(w, r, true)
}

func (s *Server) handleUnlockUser(w http.ResponseWriter, r *http.Request) {
	s.setLocked(w, r, false)
}

func (s *Server) setLocked(w http.ResponseWriter, r *http.Request, locked bool) {
	uid := chi.URLParam(r, "uid")
	s.withConn(w, r, func(c directory.Conn) {
		err := s.svc.SetLocked(r.Context(), c, uid, locked)
		switch {
		case err == nil:
		case errors.Is(err, service.ErrAdminEntry):
			writeError(w, http.StatusForbidden, adminEntryMsg)
			return
		case errors.Is(err, directory.ErrNoPassword):
			writeError(w, http.StatusConflict, noPasswordMsg)
			return
		case errors.Is(err, directory.ErrPasswordFormat):
			writeError(w, http.StatusConflict, passwordFormatMsg)
			return
		default:
			writeDirError(w, err)
			return
		}
		if locked {
			applog.Infof("lock: account %q locked", uid)
		} else {
			applog.Infof("lock: account %q unlocked", uid)
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})
}

func (s *Server) handleUserGroups(w http.ResponseWriter, r *http.Request) {
	uid := chi.URLParam(r, "uid")
	s.withConn(w, r, func(c directory.Conn) {
		gs, err := c.EffectiveGroups(r.Context(), uid)
		if err != nil {
			writeDirError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, toGroupDTOs(gs))
	})
}

// --- groups ---

func (s *Server) handleListGroups(w http.ResponseWriter, r *http.Request) {
	s.withConn(w, r, func(c directory.Conn) {
		gs, err := c.ListGroups(r.Context())
		if err != nil {
			writeDirError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, toGroupDTOs(gs))
	})
}

func (s *Server) handleGetGroup(w http.ResponseWriter, r *http.Request) {
	cn := chi.URLParam(r, "cn")
	s.withConn(w, r, func(c directory.Conn) {
		g, err := c.GetGroup(r.Context(), cn)
		if err != nil {
			writeDirError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, toGroupDTO(g))
	})
}

func (s *Server) handleCreateGroup(w http.ResponseWriter, r *http.Request) {
	var req createGroupReq
	if err := readJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	s.withConn(w, r, func(c directory.Conn) {
		g, err := s.svc.CreateGroup(r.Context(), c, req.CN, req.GIDNumber)
		if err != nil {
			handleServiceError(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, toGroupDTO(g))
	})
}

func (s *Server) handleDeleteGroup(w http.ResponseWriter, r *http.Request) {
	cn := chi.URLParam(r, "cn")
	s.withConn(w, r, func(c directory.Conn) {
		if err := c.DeleteGroup(r.Context(), cn); err != nil {
			writeDirError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})
}

func (s *Server) handleAddMember(w http.ResponseWriter, r *http.Request) {
	cn := chi.URLParam(r, "cn")
	var req memberReq
	if err := readJSON(w, r, &req); err != nil || req.UID == "" {
		writeError(w, http.StatusBadRequest, "uid required")
		return
	}
	s.withConn(w, r, func(c directory.Conn) {
		if err := c.AddMember(r.Context(), cn, req.UID); err != nil {
			writeDirError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})
}

func (s *Server) handleRemoveMember(w http.ResponseWriter, r *http.Request) {
	cn := chi.URLParam(r, "cn")
	uid := chi.URLParam(r, "uid")
	s.withConn(w, r, func(c directory.Conn) {
		if err := c.RemoveMember(r.Context(), cn, uid); err != nil {
			writeDirError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})
}

// handleServiceError maps service/validation errors. Validation errors (plain
// errors) become 400; directory sentinels keep their mapped status.
func handleServiceError(w http.ResponseWriter, err error) {
	if isDirError(err) {
		writeDirError(w, err)
		return
	}
	writeError(w, http.StatusBadRequest, err.Error())
}

func isDirError(err error) bool {
	for _, e := range []error{
		directory.ErrNotFound, directory.ErrAlreadyExists, directory.ErrPermission,
		directory.ErrInvalidCredentials, directory.ErrRangeExhausted,
	} {
		if errors.Is(err, e) {
			return true
		}
	}
	return false
}
