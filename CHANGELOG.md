# Changelog

All notable changes to this project are documented here. The format is based on
[Keep a Changelog](https://keepachangelog.com/), and the project follows
[Semantic Versioning](https://semver.org/).

## [Unreleased]

### Fixed
- **A user's own profile shows attributes with a default.** The profile left
  out an attribute the entry does not have, even when a `default` is
  configured, and showed the raw LDAP value instead of the option's label.
  It now shows what the user details show to the admin.

## [0.10.1] - 2026-12-21

Upgrading from 0.10.0: no configuration change is required.

### Changed
- **Buttons in the user details.** The actions (activation link, lock,
  rename, edit) share one line, and "Close" has a line of its own below
  them. The dialog is somewhat wider so that the German labels fit; on a
  narrow screen the actions wrap instead of running out of the dialog.

## [0.10.0] - 2026-12-21

Upgrading from 0.9: **the configuration file has a new format, and weft no
longer reads `weft.toml` at start.** Convert it once with
`weft -convert weft.toml -convert-secrets weft.secrets > weft.conf`;
"Migrating from weft.toml" in the README has the details and maps every
option. `WEFT_*` environment variables
and flags are unchanged, so a deployment configured through the environment
alone needs no change. In the Helm chart, `weft.configToml` became
`weft.config`.

### Changed
- **`weft.conf` replaces `weft.toml`.** The configuration is now written in
  the style of OpenBSD daemons such as `httpd.conf` and `relayd.conf`: one
  statement per line, blocks in braces, macros and `include`, parsed with
  [obsdconf](https://github.com/isnogudus/obsdconf).

  ```
  directory "ldaps://ldap.example.org:636" {
  	base "dc=example,dc=org"
  }

  attribute destinationIndicator {
  	label de "Externe Sichtbarkeit" en "External visibility"
  	default ShowEverywhere
  	option ShowEverywhere label de "Überall sichtbar" en "Visible everywhere"
  	option HideExternally label de "Nur lokal" en "Local only"
  }
  ```

  A file is checked as a whole and every error is reported with its line. A
  `-config` path ending in `.toml` is refused with a pointer to the
  migration. Error messages and log lines name the new statements.
- **A configuration that holds the activation secret must be private.** With
  `activation { secret "…" }` in `weft.conf` or an included file, weft
  refuses to start unless every file it read is owned by root or the user
  weft is started as and is neither group writable nor accessible by others.
  The intended place is a file of its own, read with `include`. A
  configuration without the secret may stay world readable, and
  `WEFT_ACTIVATION_SECRET` is not subject to the check.

### Added
- **`weft -convert FILE`** prints the `weft.conf` for an existing
  `weft.toml`. With `-convert-secrets FILE` the activation secret goes into a
  private file of its own, which the result includes; it is never written to
  `weft.conf`. weft reads the result back and refuses to print one that does
  not mean the same as the original. A migration aid, to be removed in a
  later release.
- **`WEFT_ACTIVATION_SECRET_FILE`** names a raw file that holds nothing but
  the activation secret, the way Docker and Kubernetes hand out secrets
  (`/run/secrets/…`, a Secret volume). It keeps the value out of the
  environment. Setting it together with `WEFT_ACTIVATION_SECRET` is an error.
- **`weft -genkey`** prints a new activation secret as a file for
  `weft.conf` to include (`weft -genkey > /etc/weft.secrets`), and
  `weft -genkey-raw` the bare value for a Docker or Kubernetes secret. weft
  still never generates a secret on its own at start.
- **`weft -n`** checks the configuration and exits. It also names macros
  that are defined but never used; a normal start logs them as warnings.

## [0.9.1] - 2026-12-21

Upgrading from 0.9.0: no configuration change is required. Entries created
from now on carry a configured `default` explicitly; entries created with
0.9.0 are not touched.

### Changed
- **A configured `default` is written when a user is created.** A new entry
  that names no other value for the attribute now carries the default
  explicitly, whether it comes from the "new user" dialog, the import wizard
  or the API. 0.9.0 left the attribute unset. Editing an existing entry
  without the attribute still shows the default and leaves the entry alone.

### Fixed
- **Import wizard: attributes with a fixed value set.** The review table now
  always has a column for such an attribute, so it can be chosen per row for
  generated test users and for files without a matching column. Rows without
  a value show the configured `default` preselected instead of "current value
  (not in the list)".

## [0.9.0] - 2026-12-21

Upgrading from 0.8.0: no configuration change is required.

### Added
- **Default option for attributes with a fixed value set.** `default` in a
  `[[user_attr]]` table names the option an entry without the attribute is
  shown as, in the user details and preselected in the editor. weft does not
  write the default to an entry that lacks the attribute, unless the
  attribute is `required`.

## [0.8.0] - 2026-12-02

Upgrading from 0.7.0: no configuration change is required. Three things are
worth a look:

- `activation_marker_attr` now also holds when a link was redeemed
  (`weft-activated:<time>:<mac>`), under the same `by self` rule as before.
  Accounts activated earlier carry no such note.
- With OpenLDAP, index `uid`, the mail attribute and `uidNumber` (README,
  "OpenLDAP"): the import wizard now asks the directory for exactly the
  values of its rows, and without an index every such question walks through
  all users.
- The one-time CSV downloads have new file names, and the login page shows
  weft's version to anyone who can reach it.

### Added
- **Account lock.** "Lock" in the user details switches an account off
  without deleting it: weft puts a `!` between the scheme and the hash of
  `userPassword` (`{CRYPT}!$2b$...`), so the server finds no password that
  matches. "Unlock" removes it, and the password from before the lock works
  again. A new password or a new activation link also ends a lock. The user
  list marks locked accounts, counts them and can show only them. A lock
  stops binds, not sessions an application already opened, and not logins
  that bypass the directory's password (SSH keys, Kerberos); see "Locking
  accounts" in the README. No configuration and no new ACL is needed. The
  admin's user list now asks the server for `userPassword` to tell locked
  accounts apart; the value never leaves weft.
  - API: `POST /api/users/{uid}/lock` and `/unlock`, `locked: true` on
    users, `GET /api/users?locked=1`.
- **Expired activation links in one go.** With `activation_marker_attr`, an
  "Expired links (n)" button above the user list opens every account whose
  link ran out unredeemed. The selected ones get new links, offered once as
  a CSV download, or are deleted. Locked accounts are listed but left alone.
  - API: `GET /api/users?pending=expired`, and every user list answer
    carries `counts: { pending, expired, locked }` for the current search.
- **When an account was activated.** With `activation_marker_attr`, redeeming
  a link turns the marker into `weft-activated:<time>:<mac>`, and the user
  details say "activated on ...". The note stays through later password
  changes; a new link replaces it. It needs nothing beyond the `by self` rule
  the marker needs anyway. Accounts activated before this version carry no
  note.
  - The note is signed with a key derived from `activation_secret`, and a
    time is shown only if the signature fits the uid: a user can remove the
    note but not make one up. Changing `activation_secret` hides the times
    recorded so far.
  - API: `activatedAt` on users.

### Changed
- **Filter buttons above the user list.** "All", "Not activated (n)", "Link
  expired (n)" and "Locked (n)" replace the checkboxes. Under the two
  activation filters the list has a column saying until when each link is
  good.
- **A refused activation link says so and nothing else.** The activation
  page used to keep its explanation and show the refusal as a small line
  below it. It now shows "activation not possible" with the reason in a box
  of its own, and what to do next.
- **Activation against a directory without the `by self` rule for
  `userPassword`** no longer answers "permission denied" above the unchanged
  page. The page says that the directory refused to set the password and
  that the link stays valid, and the log names the missing rule.
- **A new activation link is the first thing in the user details.** It
  used to appear below the groups, out of sight on a small screen. It now
  sits at the top in a highlighted box, and the dialog scrolls there.
- **The login page shows weft's version**, e.g. "weft v0.8.0". It comes with
  the pre-login status and is therefore visible to anyone who can reach the
  login page.
  - API: `version` in `GET /api/setup/status`.
- **"Refresh" in the user list and in the user details.** The list fetches
  its rows and counts anew and keeps search, filter and page, which a reload
  of the browser page would drop. In the details it shows whether a link has
  been redeemed meanwhile.
- The one-time CSV downloads have English file names:
  `weft-activation-links.csv` (was `weft-aktivierungslinks.csv`) and
  `weft-passwords.csv` (was `weft-passwoerter.csv`). The columns are
  unchanged.
- **Dialog buttons stay in view.** The buttons of every dialog now sit in a
  bar at its bottom edge while the content above scrolls, so a long form
  such as "new user" no longer has to be scrolled to the end to be
  submitted.
- With activation links on and `activation_marker_attr` unset, the user list
  and the user details now say that outstanding links are not recorded,
  instead of showing nothing.
- A tag with a pre-release part (`v0.8.0-rc1`) publishes a release candidate:
  its own image tag and chart version and a GitHub pre-release. The image
  tags `latest` and `<major>.<minor>` stay on the last full release.

### Fixed
- **The import wizard no longer loads every user before its review.** To
  tell whether its rows collide with anything it paged through the whole
  user list, 200 at a time, and every page made the server bind and read all
  users again: with 11000 users that was 55 binds and 55 full searches,
  about eight seconds against a local slapd. For up to 400 values it now
  asks the directory for exactly the uids, mail addresses and uidNumbers of
  its rows and gets the matches back, and an edit in the review asks again
  for what it brought in. A block of 100 test users among 11000 takes 75 ms
  that way, and 1 ms with an index on `uid` (see README, "OpenLDAP"). A
  larger import reads the user list once, in one request, which is cheaper
  than hundreds of search terms in a directory without that index.
  - API: `POST /api/users/lookup` with `{ uids, uidPrefixes, mails,
    uidNumbers }` returns the users matching any of them (admin only, up to
    2000 keys per request).
- "Back" from the review of generated test users returns to the
  generator's form, with what was entered there. It used to open the column
  mapping, which belongs to an uploaded file and showed nothing sensible.
- The test data for a single user and the "expired links" dialog fetch
  their users in one request instead of page by page.
  - API: `all=1` on `GET /api/users` returns every match in one answer.
- Attribute names in the directory's answers are matched without regard to
  case. A server answers with its schema's spelling (`businessCategory`); a
  different spelling in `activation_marker_attr`, `mail_attr` or a
  `[[user_attr]]` made weft read the attribute as empty -- for the marker,
  no user ever showed as "not activated".
- The API no longer renames the entry the admin logs in with (`403`), nor
  another user onto the admin uid (`409`). The UI never offered the first;
  a direct API call could do both, leaving the admin without an entry or
  creating an account nobody could log in to.

## [0.7.0] - 2026-11-30

Upgrading from 0.6.0: no configuration change is required. To see who has
not activated yet, set `activation_marker_attr` and give users write access
to that attribute in their own entry (see Added). Links issued before that
carry no marker; they keep working and are simply not shown as pending.

### Added
- **Pending activations.** With `activation_marker_attr`
  (`WEFT_ACTIVATION_MARKER_ATTR`, Helm: `weft.activation.markerAttr`) weft
  notes an outstanding activation link in the user's entry, as one value of
  the named attribute (`weft-activation:<expiry>`; no token, display only).
  The user list marks such users as "not activated" or "link expired",
  counts them and can show only them; the user details say until when the
  link is valid. The admin writes the marker when issuing a link; the user
  removes it in the same modify that sets their password on activation, and
  the admin does when setting a password through weft. That takes one more
  `by self` write rule on the directory server, for this attribute -- see
  "Pending activations" in the README for the ldapd and OpenLDAP lines.
  Without the rule activation still works and weft logs a warning; the marker
  then stays until the admin sets a password or issues a new link.
  - API: users carry `pendingActivation: { expires, expired }` while their
    link is outstanding, `GET /api/users?pending=1` lists only those, and
    `GET /api/meta` reports `activationMarker`.
  - `-dev` marks pending activations (in `businessCategory`) without setup.
- **Test data for a single new user.** With `enable_test_user_generator`
  the "new user" dialog has a "fill in test data" button. It fills the fields
  still empty the way the import wizard's generator does for whole blocks:
  made-up values for the configured extra attributes, and from the first and
  last name the display name and the uid (`anna_m007`), numbered after the
  highest one already in the directory for that name.
  For extra attributes with configured options the generator, here and in
  the import wizard, now picks one of those instead of a value the review
  would flag.
- **Mail addresses for test users.** `test_user_mail_domain`
  (`WEFT_TEST_USER_MAIL_DOMAIN`) names the parent of the test domains, one
  per German state. Generated test users then get
  `<givenname>.<surname>@<state>.<domain>`, e.g.
  `anna.mueller@bayern.test.example.org`, matching their state (`st`) where
  that attribute is configured. This applies to the "fill in test data"
  button and to the import wizard's generator; a mail domain typed into the
  wizard still wins and applies to the whole block. `GET /api/meta` reports
  the domain as `testUserMailDomain` while the generator is enabled.
- **Renaming a user from the UI.** The user details offer "Rename", for what
  so far only `POST /api/users/{uid}/rename` could do. The dialog warns that
  applications keying their accounts on the uid see a rename as one account
  deleted and another created -- mailbox, files and permissions tied to the
  old name do not move along -- and asks the admin to confirm having checked.
  It also says that `homeDirectory` stays as it is, and shows the new
  activation link when the rename replaced an outstanding one. The admin's
  own entry is not offered for renaming.

### Fixed
- **Renaming a user no longer silently loses their activation link** where
  weft can know about it. The uid is part of what a link's bind password is
  derived from, so a rename has always invalidated an outstanding link --
  0.6.0 did that without a word. With `activation_marker_attr`,
  `POST /api/users/{uid}/rename` now issues a new link for the new uid and
  returns it (`{ ok, activation }`), or says `activationLost: true` if it
  could not. Without the marker weft still cannot know; the README and the
  rename dialog now say so.

## [0.6.0] - 2026-11-29

Upgrading from 0.5.0: no configuration change is required, and nothing in the
directory has to be touched. Activation links stay off until
`activation_secret` is set; without it weft behaves as before. Anything
scripted against the JSON API should know that `POST /api/users` and the rows
of `POST /api/users/import` now accept a missing `password` (see Added), and
that the import rows no longer get a password made up by the browser.

### Added
- **Activation links.** With `activation_secret` set (at least 32 characters,
  `WEFT_ACTIVATION_SECRET`), a user can be created without a password: the
  admin gets a one-time link to pass on, and opening it makes weft generate
  the password and show it to the user once. The link cannot be used to log
  in anywhere -- not to weft, not to any other service binding against the
  directory -- because `userPassword` holds the hash of a value derived from
  the link's token with a key only weft has; activation binds as the user with
  that value and replaces it with the new password over the `by self` write
  access weft already requires. weft keeps no state for this and still has no
  service account. The admin never learns the password. Links expire after
  `activation_link_ttl` (default `168h`, `WEFT_ACTIVATION_LINK_TTL`), and the
  expiry cannot be altered in the link. Changing the secret invalidates every
  link not yet redeemed, nothing else. See "Activation links" in the README
  and `docs/activation-link-concept.md`.
  - "New user" offers "create activation link" (the default once the feature
    is on) next to "set a password", and shows the link after creating.
  - The user details gained "create activation link" for an existing user --
    the answer to a forgotten password and to an expired link. The current
    password stops working with that click.
  - The bulk import gives rows without a password an activation link and
    offers the links as `weft-aktivierungslinks.csv` (`uid,link,expires`).
    Rows that bring a password keep it; test users from the generator get
    generated passwords, not links.
  - API: `POST /api/activate` (`{uid, token}` -> `{uid, password}`; public,
    rate-limited per client IP separately from logins; `401` invalid or used
    up, `410` expired, `404` when the feature is off),
    `POST /api/users/{uid}/activation` (admin; a new link for an existing
    user), `activation: {token, expires}` in the answers of `POST /api/users`
    and `POST /api/users/import` for users created without a password, and
    `activationEnabled` / `activationLinkTtlSeconds` in `GET /api/meta`.
  - `-dev` has the feature on with a fixed, public key, so the flow can be
    tried without setup. The demo profile in `compose.yml.example` sets a demo
    key; the Helm chart reads the key from an existing Secret
    (`weft.activation.secretName`).
- `generatePassword: true` on `POST /api/users` and on import rows has the
  server generate the password and return it once in the answer.
- `GET /api/password/suggest` (admin) returns one generated password.

### Changed
- **Passwords are generated on the server** (`crypto/rand`) instead of in the
  browser, in the same format as before (`k3pa.7xmq.e2tn`). "Vorschlagen"
  asks the server; the bulk import no longer invents a password per row in
  the review table -- a row without one shows what it will get (a link, or a
  generated password) and receives it during the import. A password typed
  into the review table still wins.
- Responses that carry a password or an activation token are sent with
  `Cache-Control: no-store`.

## [0.5.0] - 2026-10-09

Upgrading from 0.4.0: deployments behind relayd, httpd, nginx, a Kubernetes
Ingress or any other reverse proxy must now set `trusted_proxies` (e.g.
`trusted_proxies = ["127.0.0.1"]` for relayd on the same host, or
`weft.trustedProxies` in the Helm chart) to keep per-client login rate
limiting. Without it weft no longer believes `X-Forwarded-For` and keys the
limit on the proxy's address, so all clients share one bucket of five attempts
per minute. Anything matching on the text of API error messages must expect
English now (see Changed).

### Security
- **The login rate limit can no longer be bypassed with a forged
  `X-Forwarded-For`.** weft took the client IP from the header's first entry,
  which is whatever the client sent, so a fresh value per request bought a fresh
  bucket -- with or without a proxy. chi's `RealIP` middleware did the same with
  `X-Real-IP` and `True-Client-IP` and has been removed. The header is now only
  read when the connection comes from a trusted proxy, and then from the right:
  the client IP is the rightmost address that is not itself a trusted proxy.

### Added
- `trusted_proxies` option (default empty, `WEFT_TRUSTED_PROXIES`
  comma-separated): CIDRs or bare IPs of the reverse proxies whose
  `X-Forwarded-For` weft believes. The Helm chart exposes it as
  `weft.trustedProxies`.
- **Kubernetes support.** Releases now publish a container image for
  linux/amd64 and linux/arm64 (`ghcr.io/isnogudus/weft`) and a Helm chart
  (`oci://ghcr.io/isnogudus/charts/weft`). The chart runs a single hardened
  replica (non-root, read-only root filesystem, no capabilities), uses
  `/api/healthz` for readiness and a TCP check for liveness, and takes the
  configuration as values, extra `WEFT_*` variables, an optional `weft.toml`
  and an optional CA certificate. CI lints the chart and installs it in a kind
  cluster on every pull request.

### Changed
- **API error messages are English.** The `error` field of non-2xx responses
  was German (`"nicht gefunden"`, `"ungültige Anfrage"`, ...) and is now
  English (`"not found"`, `"invalid request"`, ...), matching the validation
  messages that already were. The German UI translates them back, so it looks
  as before; the English UI no longer shows German server errors. Anything
  matching on the old German text needs updating; the status codes are
  unchanged.
- The Dockerfile builds the frontend and the Go binary on the build host's
  architecture and cross-compiles, so multi-arch image builds need no
  emulation for those stages.

## [0.4.0] - 2026-10-09

Upgrading from 0.3.0: no configuration change is required, and nothing in the
directory has to be touched. The new `admin_can_change_own_password` defaults
to true, so the admin keeps "Mein Passwort". Passwords suggested by weft now
look like `k3pa.7xmq.e2tn` instead of German passphrases. Anything scripted
against `POST /api/me/password` as the admin should expect 409 (admin_dn is
the rootdn), 502 (written but unconfirmed) and, with the option off, 403.

### Added
- `admin_can_change_own_password` option (default true,
  `WEFT_ADMIN_CAN_CHANGE_OWN_PASSWORD`). Set false to hide "Mein Passwort" in
  the admin session and refuse the change with 403, e.g. when the admin is the
  rootdn and its password lives in the server configuration anyway.

### Changed
- **Generated passwords are random instead of German passphrases.**
  "Vorschlagen" and the bulk import now produce passwords like
  `k3pa.7xmq.e2tn`, the method of password-generator with lowercase and digits
  only: 12 characters, at least one of each, without `l`/`o` and `y`/`z`, in
  dot-separated blocks of four (60 bits, ample behind bcrypt). The passphrase
  word lists (~200 KB) are gone from the frontend.

### Fixed
- **The admin can change their own password again.** The change was written
  to `<user_id_attr>=<admin_uid>,ou=people,<base>` instead of the configured
  `admin_dn`, so with an admin entry outside `ou=people` (e.g.
  `cn=admin-dev,ou=admins,<base>`) it failed with "nicht gefunden". It now
  targets `admin_dn`, and only reports success once the new password actually
  binds. When `admin_dn` is the server's rootdn -- with no entry, or with one
  that slapd/ldapd ignore for the bind, as in `osixia/openldap` -- weft refuses
  with an explanation (change `rootpw` / `olcRootPW` on the server) and sets
  the entry back to the password it just bound with, instead of claiming a
  change that does not take effect and breaking the session. If the check
  fails for another reason (directory unreachable), weft keeps the change and
  reports it as unconfirmed rather than rolling back a change that may be in
  effect.

## [0.3.0] - 2026-08-20

Upgrading from 0.2.0: the setup wizard now runs *inside* an admin session --
log in with the rootpw first, then confirm the bootstrap. Anything scripted
against the JSON API needs adjusting: `POST /api/setup/bootstrap` requires an
admin session and no longer takes a password, and `GET /api/setup/status` no
longer reports `provisioned` (that moved to `needsSetup` on `/api/me`). No
configuration change is required, and nothing in the directory has to be
touched.

### Added
- **`GET /api/healthz`** — a real health endpoint: `200 {"status":"ok",
  "ldap":"up"}` while the directory server answers, `503` while it does not, so
  a supervisor can act on the status code alone. The body deliberately says no
  more than that (no admin DN, no LDAP address, no error text — the endpoint is
  unauthenticated; the reason is logged at `warn`). The probe connects and
  disconnects without binding or searching, so it needs no credentials and no
  anonymous access. Results are cached briefly and shared with
  `GET /api/setup/status`, so polling — and the SPA's own call on every page
  load — no longer costs one LDAP connection per request; concurrent probes
  coalesce into one dial. The Docker image gained a matching `HEALTHCHECK`, and
  `contrib/relayd.conf.example` carries the `check http "/api/healthz" code 200`
  variant, commented out with the single-host trade-off spelled out.
- **`log_level`** (`debug` | `info` | `warn` | `error`, default `info`; also
  `WEFT_LOG_LEVEL` / `-log-level`), independent of `log`, which keeps picking
  only the destination. `warn` switches the per-request access log off for a
  quiet production instance. `debug` adds one line per LDAP operation -- dial,
  bind DN, search base/filter/result count, add/modify/delete DN -- which is
  what makes a directory problem visible in weft's own log instead of only in
  the server's. Credentials never appear: `userPassword` is written pre-hashed
  and never logged, and a modify logs attribute names, not values. Towards
  syslog the level now also selects the severity (`LOG_DEBUG`/`LOG_INFO`/
  `LOG_WARNING`/`LOG_ERR`) rather than logging everything as INFO; on stderr,
  non-info lines carry a `debug: ` / `warning: ` / `error: ` prefix. Under
  privsep both processes resolve the same level, so the worker's LDAP debug
  lines appear in the same stream.

### Fixed
- **The setup wizard no longer loops on servers that deny anonymous access.**
  Whether the base structure exists was probed on an *unauthenticated*
  connection. OpenLDAP answers such a search by filtering the entry out rather
  than erroring, so with ACLs like the ones this README recommends
  (`by * none`), weft read a fully provisioned directory as a fresh one: the
  bootstrap succeeded, the following status check still said "not provisioned",
  and the wizard reappeared forever. The check now runs after login on the
  bound connection, where the rootdn bypasses ACLs.

### Changed
- **The setup wizard moved inside the admin session.** Log in as the admin uid
  first (the rootdn is synthetic, so this works on an empty directory); if the
  base structure is missing, the session shows the wizard, which bootstraps
  with the credentials it already holds instead of asking for the rootpw a
  second time. `POST /api/setup/bootstrap` now requires an admin session, so
  there is no longer an unauthenticated endpoint that confirms a guessed
  rootpw. `GET /api/setup/status` reports reachability only (a connect, no
  search, no bind) and no longer carries `provisioned`; `/api/me` gained
  `needsSetup`.
- With `allow_admin = false` the wizard is consequently unreachable — such a
  directory must be provisioned beforehand. Logged as a note at startup.

## [0.2.0] - 2026-06-07

### Added
- **Privilege separation** (Unix) is now the process model for every non-`-dev`
  run. A small privileged monitor opens LDAP connections (DNS + connect, TCP or
  the ldapi socket) and passes the connected descriptors to a re-exec'd,
  unprivileged worker over a `socketpair` (`SCM_RIGHTS`). Started as root the
  worker `chroot(2)`s to `/var/empty` and drops privileges to `_weft`; without
  root those steps are skipped but the same split applies. On OpenBSD the monitor
  and worker are confined with `pledge(2)`/`unveil(2)` to minimal promise sets and
  paths. The monitor stops the worker by closing a shutdown pipe (no `kill`/`proc`);
  if the monitor dies the worker follows rather than being orphaned.
  `SIGHUP`/`SIGINT`/`SIGTERM` all shut down cleanly. Controlled by `sandbox` /
  `chroot` / `user` / `group`. `-dev` and non-Unix platforms run single-process.
- Connect to ldapd over a local Unix socket via an `ldapi://` `ldap_url` (e.g.
  `ldapi:///var/run/ldapi`). The connection is local and secured by filesystem
  permissions, so `tls_mode` / `ca_cert_file` / `insecure_skip_verify` /
  `allow_plain_bind` are ignored.
- Optional syslog logging (`log = "syslog"`, `syslog_tag`). Under privsep the
  non-chrooted monitor owns the syslog connection (reconnecting across syslogd
  restarts, with an stderr fallback) and forwards the chrooted worker's log lines,
  so the worker never needs `/dev/log` in its chroot.
- `allow_admin` option (default true). Set false for a self-service-only
  deployment: the admin uid is rejected at login, so no admin/management UI is
  reachable. The active mode is logged at startup ("admin login: ENABLED/DISABLED").
- Idle auto-logout: the server expires sessions after `session_timeout` of
  inactivity (sliding); the SPA now switches to the login view on expiry.
- `-insecure` flag / `insecure_skip_verify` to skip LDAP TLS verification for a
  self-signed server (with a startup warning).
- runit service example under `contrib/runit/` (foreground `run` + `svlogd`
  `log/run`).

### Changed
- The ldapd TLS configuration (CA file / system trust store) is loaded once at
  startup; LDAP connections are built from an injected raw dialer plus an explicit
  TLS step (instead of `ldap.DialURL`), shared by the default network dialer and
  the privsep fd-based dialer.

## [0.1.0] - 2026-06-07

First public release.

### Added
- Single static binary: Go backend serving an embedded Svelte 5 SPA, with a
  JSON API. Cross-compiles to `openbsd/amd64`.
- Passthrough-bind authentication against an external LDAP server (target:
  OpenBSD `ldapd`). No service account; sessions re-bind as the logged-in user.
- Admin = the ldapd `rootdn`. Configurable admin bind DN (`admin_uid` /
  `admin_dn`), logged at startup and shown in the setup wizard.
- Opinionated directory layout: `ou=people` (RDN `uid`), `ou=groups`
  (posixGroup only), a shared default primary group.
- Users with optional POSIX and Mail profiles; collision-safe uid/gid
  auto-allocation with admin override; bcrypt `{CRYPT}` passwords.
- Groups: create/delete, member management, effective-group view (primary via
  gidNumber + supplementary via memberUid).
- uid rename via add → memberUid fix-up → delete (ldapd has no ModifyDN).
- Setup wizard that provisions the base entry, OUs and default group on an empty
  directory (idempotent).
- Self-service: view own profile/groups, change own password.
- Read-only user detail view (click a row); admin can jump to editing.
- Bilingual UI (German/English) with a runtime toggle, persisted per browser.
- Security: server-side sessions, `HttpOnly`/`Secure`/`SameSite=Strict` cookies,
  CSRF synchronizer token, login rate limit, TLS to the LDAP server, optional
  `-insecure` for self-signed certs, request logging.
- Docs and OpenBSD operational examples: `weft.toml`, `ldapd.conf` (schema +
  ACLs), `rc.d` service, `relayd` TLS termination.

[Unreleased]: https://github.com/isnogudus/weft/compare/v0.10.1...HEAD
[0.10.1]: https://github.com/isnogudus/weft/releases/tag/v0.10.1
[0.10.0]: https://github.com/isnogudus/weft/releases/tag/v0.10.0
[0.9.1]: https://github.com/isnogudus/weft/releases/tag/v0.9.1
[0.9.0]: https://github.com/isnogudus/weft/releases/tag/v0.9.0
[0.8.0]: https://github.com/isnogudus/weft/releases/tag/v0.8.0
[0.7.0]: https://github.com/isnogudus/weft/releases/tag/v0.7.0
[0.6.0]: https://github.com/isnogudus/weft/releases/tag/v0.6.0
[0.5.0]: https://github.com/isnogudus/weft/releases/tag/v0.5.0
[0.4.0]: https://github.com/isnogudus/weft/releases/tag/v0.4.0
[0.3.0]: https://github.com/isnogudus/weft/releases/tag/v0.3.0
[0.2.0]: https://github.com/isnogudus/weft/releases/tag/v0.2.0
[0.1.0]: https://github.com/isnogudus/weft/releases/tag/v0.1.0
