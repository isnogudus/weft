# weft

[![CI](https://github.com/isnogudus/weft/actions/workflows/ci.yml/badge.svg)](https://github.com/isnogudus/weft/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/isnogudus/weft)](https://github.com/isnogudus/weft/releases)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

A small, opinionated web UI to administer users and groups in an **existing,
external LDAP server** — OpenBSD [`ldapd(8)`](https://man.openbsd.org/ldapd.8)
(the original target) or **OpenLDAP** (`type openldap`).
weft does *not* embed a directory; it is a thin, single-binary admin front-end
that authenticates **through the LDAP itself** (passthrough bind).

The UI is bilingual (German/English, switchable at runtime); the code,
identifiers and API are English.

## Highlights

- **Single static binary.** The Svelte SPA is built and embedded via `embed.FS`;
  there is no Node runtime at runtime. Cross-compiles cleanly to `openbsd/amd64`.
- **Minimal config.** At its core just the directory URL + the base DN + a TLS mode.
- **No service account.** Every session re-binds as the logged-in user; the
  directory's own ACLs do the enforcing.
- **Opinionated structure.** `ou=people` (RDN `uid`), `ou=groups` (posixGroup
  only), a shared default primary group, bcrypt `{CRYPT}` passwords.
- **Bilingual UI.** German/English, toggled in the header (DE/EN) and remembered
  per browser; defaults to the browser language.
- **Paginated user list.** LDAP has no offset-based pagination, so weft fetches
  and sorts the full (search-)filtered result set server-side and pages it
  from there; a persistent "N users total" count stays visible independent of
  the current search or page.
- **Activation links.** With the activation secret set, a new user gets no
  password from the admin but a one-time link: opening it generates the
  password and shows it to the user once. The link cannot be used to log in
  anywhere, the admin never learns the password, and weft still keeps no
  state and no service account — see [Activation links](#activation-links).
  With `marker attribute` the user list shows who has not activated
  yet, and accounts whose link ran out can be given new links or deleted in
  one go.
- **Account lock.** An account can be locked and unlocked again: locked, it
  cannot log in anywhere, and unlocking makes the password it had work again
  — see [Locking accounts](#locking-accounts).
- **Bulk import.** Upload a CSV, Excel (.xlsx) or Apple Numbers user list, map
  its columns, review/edit every row in the browser, then create the users.
  Files are parsed client-side. Rows without a password get an activation link
  (or, without the activation secret, a generated password — see
  [Security](#security)); links and passwords are offered once as a CSV
  download (never stored). An
  optional test-user generator (`test users`, off by default)
  adds a second entry point that creates a block of synthetic users instead of
  reading a file, optionally with one uniform password for the whole batch —
  for load-testing/demo data. Generated rows may share a mail address (several
  test logins for one real developer/tester); the reviewer only treats a
  duplicate mail as an error for actual file imports. The same switch adds a
  "fill in test data" button to the dialog for a single new user. With
  `test users { mail domain … }` test users get a mail address in the test domain
  of their state (`anna.mueller@bayern.<domain>`), so those domains have to
  exist if the mail is meant to arrive.
- **Configurable attributes.** `attribute` statements in `weft.conf` add
  further single-valued attributes (telephoneNumber, ou, st, …) to the forms,
  the API and the import — e.g. everything a Matrix user-directory sync reads.
- **Process sandboxing.** After reading its files, when started as root weft
  `chroot(2)`s and drops privileges to `_weft` (Linux, macOS, FreeBSD, the BSDs);
  on OpenBSD it additionally applies `pledge(2)`/`unveil(2)`.
- **Operable.** `GET /api/healthz` answers `200`/`503` depending on whether the
  directory is reachable (the Docker image has a matching `HEALTHCHECK`), and
  `log level` turns the access log off (`warn`) or adds a line per LDAP
  operation (`debug`) when a directory problem needs diagnosing.

## Authorization model (read this)

ldapd's ACLs **cannot express group membership** — a rule's subject is only
`by any`, `by self`, or `by <single dn>`. weft therefore uses the simplest model
ldapd can enforce honestly:

- **Admin = the ldapd `rootdn`.** You log in by typing the admin uid
  (`admin uid`, default `admin`); the session then binds as the admin DN, which
  must equal ldapd's `rootdn`. The bind DN is `admin dn` if set, otherwise the
  derived `uid=<admin_uid>,ou=people,<base>`. weft **prints the resolved admin
  bind DN at startup** and shows it in the setup wizard so you can match it to
  `rootdn`. The rootdn bypasses ACLs, so it can create/modify everything; it is
  synthetic and need not exist as an entry.
  "Change password" in the admin session writes `userPassword` on `admin dn`
  itself. That works when `admin dn` is a real entry (on OpenLDAP, e.g. a
  dedicated admin account granted rights via `olcAccess`); a synthetic rootdn's
  password lives in `ldapd.conf` (`rootpw`) or `olcRootPW` and weft says so
  instead of changing it. To hide the option altogether, set
  `no admin password change`.
- **Everyone else = self-service only.** They may view their own profile/groups
  and change their own password (`by self` write, restricted to `userPassword`
  — plus the one attribute named by `marker attribute`, if you use
  [pending activations](#pending-activations)).

weft applies the **same model to OpenLDAP**: one admin DN (the `rootdn`),
self-service for everyone else. OpenLDAP could express more (group-based ACLs,
delegated admins), but weft deliberately keeps one authorization model across
both servers.

## OpenLDAP

Set the flavor and, typically, the rootdn shape:

```
directory "ldaps://ldap.example.org:636" {
	type openldap
	base "dc=example,dc=org"
	admin dn "cn=admin,dc=example,dc=org"   # must equal olcRootDN
}
```

Differences from ldapd that weft handles for you:

| | ldapd | OpenLDAP |
|---|---|---|
| uid rename | add-new → fixup `memberUid` → delete-old (not atomic) | **ModifyDN** (atomic for the entry) → fixup `memberUid` |
| suffix entry | created by the setup wizard | usually pre-created; the wizard tolerates “already exists” |
| rootdn | `rootdn`/`rootpw` in `ldapd.conf` | `olcRootDN`/`olcRootPW` in `cn=config` |

The passwords weft writes (`{CRYPT}$2b$…` = bcrypt) verify on bind if slapd's
libcrypt supports bcrypt (standard on OpenBSD; on most Linux distributions
glibc's crypt supports `$2b$`; verify with a test bind).

ACLs matching the weft model (`olcAccess` on the database, order matters):

```
olcAccess: {0}to attrs=userPassword
  by self =w
  by anonymous auth
  by * none
olcAccess: {1}to *
  by self read
  by users read
  by * none
```

That is the `cn=config` form. A server configured through `slapd.conf` takes
the same rules as `access` directives in the section of the database, after
its `database` and `suffix` lines; `olcAccess:` is not a `slapd.conf`
directive and keeps slapd from starting. Continuation lines must start with
white space:

```
access to attrs=userPassword
    by self =w
    by anonymous auth
    by * none
access to *
    by self read
    by users read
    by * none
```

Check the file before restarting: `slaptest -u -f /path/to/slapd.conf`.

The first rule whose `to` matches decides, so the `userPassword` rule has to
come before any `to *`. If the directory already has rules, keep them and put
only what is missing in front: the catch-all above denies anonymous reads,
which other services of yours (a mail server looking up users before it
binds, say) may rely on.

A catch-all there must be, though. A database without any access rule lets
everyone read everything; as soon as it has one, slapd ends the list with an
implicit `access to * by * none`. The `userPassword` rule alone therefore
makes every other attribute unreadable to everyone but the rootdn: users
cannot see their own entry in weft, other services find nothing, and an
activation sets the password but leaves the marker behind (logged). To keep
what an unconfigured database allowed, end the list with
`access to * by * read`.

**Index what weft searches for.** Before an import weft asks which of the
new uids, mail addresses and uidNumbers are taken. Without an index slapd
compares every user with every value asked for; with one the answer does not
depend on the size of the directory (100 uids among 11000 users: 75 ms
without, 1 ms with). In `slapd.conf`, in the section of the database:

```
index objectClass,uid,mail,uidNumber eq
```

Name the attributes weft is configured with (`naming attribute`, the mail attribute,
`mail alias attribute`). An index added to an existing database has to be built
once, with slapd stopped: `slapindex -f /path/to/slapd.conf uid mail
uidNumber`, run as the user slapd runs as.

The rootdn bypasses ACLs and needs no rule. `{1}` grants authenticated users
read (needed for the UI's own-profile and group views); tighten `by users read`
to `by self read` if users must not see each other. Anonymous needs nothing
beyond `auth` on `userPassword`: weft performs no unauthenticated reads, not
even for the setup wizard (see [First-run setup](#first-run-setup)).

## Directory layout weft manages

```
dc=example,dc=org
├── ou=people            users, RDN uid
│   └── uid=alice        inetOrgPerson (+ posixAccount, + mail — optional)
└── ou=groups            groups, posixGroup only
    └── cn=users         the default primary group (gidNumber on each user)
```

- **User** = `inetOrgPerson` base, with optional **POSIX** (`posixAccount`:
  uidNumber/gidNumber/homeDirectory/loginShell/gecos — required for shell
  accounts) and optional **Mail** (`mail` + aliases) profiles.
- **Group** = `posixGroup` with `cn`, `gidNumber`, `memberUid` (uid-based, may be
  empty). Primary group is the user's `gidNumber`; supplementary groups are
  `memberUid` entries. weft merges both for the effective view.
- **uid/gid numbers** are auto-allocated (smallest free in the configured range,
  serialised by an app-side lock) and can be overridden by the admin.
- **Renaming a user** ("Rename" in the user details) changes the uid and with
  it the DN, and moves the `memberUid` entries along. Password, `uidNumber`
  and `homeDirectory` stay as they are. Be careful with it: an application
  that keys its accounts on the uid or the DN sees one account deleted and
  another created, so a mailbox, files or permissions tied to the old name
  do not move along. On ldapd the entry really is a new one (see
  [Verified ldapd facts](#verified-ldapd-facts)); on OpenLDAP the entry and
  its `entryUUID` are kept, which helps applications that key on that.
  The entry the admin logs in with cannot be renamed, and no user can be
  renamed onto the admin uid; the API refuses both.

### Locking accounts

"Lock" in the user details switches an account off without deleting it or
losing its password. weft puts a `!` between the scheme and the hash of
`userPassword`, the way `passwd -l` does in a shadow file:

```
userPassword: {CRYPT}$2b$12$...      before
userPassword: {CRYPT}!$2b$12$...     locked
```

The server still sees a `{CRYPT}` value, and no password verifies against
it. "Unlock" removes the `!`, and the password from before the lock works
again — nobody has to know it, and nothing is hashed anew.

- **What it stops:** every bind as that user. That covers weft itself
  (an open weft session ends with the next request, since weft binds for
  each one) and every application that checks passwords against the
  directory.
- **What it does not stop:** sessions an application opened before the lock,
  and logins that never ask the directory for the password — SSH keys,
  Kerberos, tokens an application issued itself. The entry also stays
  visible to everything that reads the directory, group memberships
  included.
- **A new password or a new activation link also unlocks**, because both
  replace the value the lock is kept in. The dialogs say so beforehand.
- **Pending activations can be locked too.** The link is dead while the lock
  is on and works again after the unlock, if it has not expired by then.
- The lock travels with a rename.
- The user list marks locked accounts, counts them and can show only them.

weft locks a value only in a scheme the server verifies as a hash: `{CRYPT}`,
`{SHA}` and `{SSHA}` on ldapd; on OpenLDAP also `{MD5}`, `{SMD5}`, the
`{SHA256}`/`{SHA384}`/`{SHA512}` family with and without salt, and
`{ARGON2}`. Everything weft writes is `{CRYPT}`. An entry without a
password, with a cleartext one or with a pass-through value such as
`{SASL}` is refused with a message rather than half locked. The entry the
admin logs in with cannot be locked.

Locking needs no new ACL: it is the admin (the rootdn) who reads and
rewrites `userPassword`. An admin DN that is not the rootdn needs read
access to `userPassword`, which the write-only rule above does not give.

### Naming users by cn instead of uid

Some directories (notably Matrix/Synapse LDAP setups, where
[matrix-synapse-ldap3](https://github.com/matrix-org/matrix-synapse-ldap3)'s
`attributes.uid` config key commonly maps to `cn`) name user entries
`cn=<value>,ou=people,<base>` instead of `uid=<value>,...`. Set
`naming attribute cn` in the directory block of `weft.conf` and weft uses `cn` as the RDN, login name,
and `memberUid` value everywhere instead of `uid`.

The identifier keeps the same strict charset regardless of which attribute
backs it (see `service.ValidName`): Synapse's own registration check rejects
localparts with spaces, uppercase, or non-ASCII characters outright (HTTP 400
`INVALID_USERNAME`), so `cn` must hold a short login handle (`jdoe`) here, not
a full display name ("Jane Doe") — `givenName`/`sn`/`displayName` remain free
text for that. Because LDAP requires an entry's RDN value to be one of its own
attribute's values, `cn` can't independently hold a different display string
in this mode: weft's user form has no separate "cn" field when
`naming attribute cn`, and the API forces `cn` to equal the identifier on
write regardless of what's submitted.

## Verified ldapd facts

These shaped the design (checked against the ldapd source and man pages):

| Fact | Consequence in weft |
|------|---------------------|
| Ships `core`, `inetorgperson`, `nis` schemas and **enforces** loaded schema | Entries carry the full objectClass chain and all MUST attributes |
| **No ModifyDN/ModRDN** operation | uid rename is done as *add-new → fix memberUid → delete-old* (not atomic) |
| Bind verifies `{CRYPT}` (= bcrypt on OpenBSD), `{SHA}`, `{SSHA}` | weft writes `userPassword: {CRYPT}$2b$...`; it never verifies hashes itself and reads them only to copy them verbatim in a uid rename and for the [account lock](#locking-accounts) |
| A value in any other scheme, or in none, is compared as **cleartext** | weft locks only values in the three schemes above; `{CRYPT}!$2b$...` stays a `{CRYPT}` value that no password matches |
| ACL subjects are only `any` / `self` / a single DN | Admin = rootdn; users limited to `by self` userPassword writes |
| The namespace suffix entry is **not** auto-created | the setup wizard creates the base entry (`dc=`/`o=`/`ou=`) before the OUs, so the directory may start empty |

## Build

Requires Go (see the version in [`go.mod`](go.mod)) and Node ≥ 20 — both only on
the build host. The resulting binary has no runtime dependencies.

```sh
make build            # builds the SPA, then the host binary -> ./weft
make build-openbsd    # cross-compiles a static binary -> ./weft.openbsd-amd64
make test             # Go tests (no LDAP needed; uses the in-memory Fake)
```

`make web` builds just the frontend into `web/dist` (embedded by `web/embed.go`).
The frontend must be built before the Go binary, because the SPA is embedded via
`embed.FS` — the `make` targets handle that ordering for you. A placeholder
`web/dist/index.html` is committed so `go test`/`go vet` work without Node.

### Cross-compiling for OpenBSD

The whole point is to develop on any platform and ship one static binary to
OpenBSD. The easiest way:

```sh
make build-openbsd        # -> ./weft.openbsd-amd64
```

That target first builds the SPA, then runs, in effect:

```sh
GOOS=openbsd GOARCH=amd64 CGO_ENABLED=0 \
  go build -trimpath -ldflags '-s -w -X main.version=<version>' \
  -o weft.openbsd-amd64 ./cmd/weft
```

Notes:

- `CGO_ENABLED=0` keeps it pure Go — no libc linkage, no cross C toolchain
  needed. The binary is self-contained (it still uses OpenBSD's `ld.so`, which is
  always present).
- `<version>` comes from `git describe` via the Makefile (e.g. `v0.1.0`); it is
  reported by `weft -version`.
- For the arm64 port, set `GOARCH=arm64` instead.
- No Go, Node or other tooling is required **on the OpenBSD target** — only the
  binary and a config file.

Copy the artifact over and install it (see [Deploy on OpenBSD](#deploy-on-openbsd)):

```sh
scp weft.openbsd-amd64 you@host:/tmp/weft
# on the host:
doas install -o root -g bin -m 0555 /tmp/weft /usr/local/bin/weft
```

## Configure & run

Copy [`weft.conf.example`](weft.conf.example) to `weft.conf` and edit. Then:

```sh
./weft -n -config weft.conf     # check the file, start nothing
./weft -config weft.conf
```

`weft.conf` is written like the configuration of an OpenBSD daemon
(`httpd.conf`, `relayd.conf`): one statement per line, braces for blocks and
lists, `#` for comments. The minimal file is

```
directory "ldaps://ldap.example.org:636" {
	base "dc=example,dc=org"
}
```

- Values with spaces or special characters go in double quotes; plain words
  need none.
- `name = "value"` at top level defines a macro, used as `$name`.
- `include "file"` reads another file at that point; a relative path is
  relative to the including file.
- A switch is on when it is written and off with `no` in front:
  `cookie secure`, `no cookie secure`.
- Durations take units: `30m`, `12h`, `7d`, `1h30m`.
- weft reports every error of a file in one run, as `file:line: message`,
  and warns about macros that are defined but never used.

The parser is [obsdconf](https://github.com/isnogudus/obsdconf).

Config precedence: defaults < `weft.conf` < `WEFT_*` env vars < flags. Flags:
`-config`, `-n` (check the configuration and exit), `-genkey` /
`-genkey-raw` (print a new activation secret and exit), `-convert` /
`-convert-secrets` (turn a `weft.toml` into a `weft.conf`, see
[Migrating from weft.toml](#migrating-from-wefttoml)), `-listen`, `-insecure`
(skip LDAP TLS certificate verification — prefer `ca file`), `-log-level`,
`-dev`, `-dev-rootpw`, `-version`.

### Options

Everything weft reads, with its built-in default. Options with no env variable
are file-only — mount a `weft.conf` and pass `-config` (that is what the
Docker examples do for the `attribute` statements).

| Statement | Default | Env / flag | What it does |
|---|---|---|---|
| **`directory URL { … }`** | | | |
| `directory "URL"` | — (required) | `WEFT_LDAP_URL` | `ldaps://`, `ldap://` or `ldapi:///path/to/socket`; the URL may be left out (`directory { … }`) when it comes from the environment |
| `base "DN"` | — (required) | `WEFT_BASE_DN` | namespace suffix, e.g. `dc=example,dc=org` |
| `type ldapd\|openldap` | `ldapd` | `WEFT_DIRECTORY` | server flavor |
| `naming attribute uid\|cn` | `uid` | `WEFT_USER_ID_ATTR` | naming attribute for users |
| `tls ldaps\|starttls\|plain` | `ldaps` | `WEFT_TLS_MODE` | transport security to the LDAP server; ignored for `ldapi://` |
| `ca file "PATH"` | system trust store | `WEFT_CA_CERT_FILE` | CA that signed the LDAP server certificate |
| `no tls verify` | verify | `WEFT_INSECURE_SKIP_VERIFY`, `-insecure` | accept any LDAP certificate (warns at startup) |
| `plain bind` | off | `WEFT_ALLOW_PLAIN_BIND` | required opt-in for `tls plain` |
| `admin uid "NAME"` | `admin` | `WEFT_ADMIN_UID` | the login name that means "admin" |
| `admin dn "DN"` | `<naming attribute>=<admin uid>,ou=<people ou>,<base>` | `WEFT_ADMIN_DN` | the bind DN — must equal the server's rootdn |
| `no admin login` | login allowed | `WEFT_ALLOW_ADMIN` | self-service only, no admin login, no wizard |
| `no admin password change` | offered | `WEFT_ADMIN_CAN_CHANGE_OWN_PASSWORD` | no "change password" in the admin session (e.g. when the admin is the rootdn) |
| `people ou "NAME"` | `people` | — | OU holding user entries |
| `groups ou "NAME"` | `groups` | — | OU holding group entries |
| `primary group "NAME"` | `users` | — | default primary group created by the wizard |
| `uid range MIN MAX` | `10000 59999` | — | allocation range for `uidNumber` |
| `gid range MIN MAX` | `10000 59999` | — | allocation range for `gidNumber` |
| `home "TEMPLATE"` | `/home/{uid}` | — | `{uid}` is replaced by the login name |
| `shell "PATH"` | `/bin/ksh` | — | `loginShell` for new POSIX profiles |
| `mail attribute "NAME"` | `mail` | — | attribute holding the primary address |
| `mail alias attribute "NAME"` | *(none)* | — | attribute for aliases; without it they are extra values of the mail attribute |
| `extra classes { … }` | — | — | auxiliary objectClasses needed by extra attributes |
| **Extra user attributes** | | | |
| `attribute NAME …` | — | — | one statement per attribute. On one line: `label de "…" en "…"`, `required`, `default VALUE`. In a block additionally `option VALUE [label de "…" en "…"]` for a fixed value set; `default` then names the option written to new entries and shown for existing entries without the attribute, and `option ""` clears the attribute |
| `test users` | off | `WEFT_TEST_USER_GENERATOR` | offer synthetic test users in the import wizard, and a "fill in test data" button for a single new user |
| `test users { mail domain "DOMAIN" }` | *(none)* | `WEFT_TEST_USER_MAIL_DOMAIN` | parent of the test users' mail domains, one per German state: `anna.mueller@bayern.<domain>`; without it no mail address |
| **`password { … }`** | | | |
| `bcrypt cost N` | `12` | `WEFT_BCRYPT_COST` | cost of the `{CRYPT}$2b$` hash weft writes |
| `max length N` | `72` | — | bcrypt truncates beyond 72 bytes |
| **`activation { … }`** | | | |
| `secret "KEY"` | *(none = off)* | `WEFT_ACTIVATION_SECRET`, `WEFT_ACTIVATION_SECRET_FILE` | HMAC key for [activation links](#activation-links), at least 32 characters; a file holding it must be private (see there); changing it invalidates every link not yet redeemed and hides the recorded activation times |
| `link ttl DURATION` | `7d` | `WEFT_ACTIVATION_LINK_TTL` | how long a link stays redeemable after it was issued |
| `marker attribute NAME` | *(none = off)* | `WEFT_ACTIVATION_MARKER_ATTR` | LDAP attribute in which weft notes an outstanding link, so the user list can show [who has not activated yet](#pending-activations); needs a `by self` write rule for that attribute |
| **Sandbox (Unix; no-op elsewhere)** | | | |
| `no sandbox` | sandboxed | `WEFT_SANDBOX` | master switch for pledge/unveil + privsep confinement |
| `chroot "DIR"` / `no chroot` | `/var/empty` | `WEFT_CHROOT` | worker chroot when started as root |
| `user "NAME"` / `no user` | `_weft` | `WEFT_USER` | user the worker drops to; `no user` keeps the uid |
| `group "NAME"` | *(user's primary)* | `WEFT_GROUP` | group the worker drops to |
| **Logging** | | | |
| `log to stderr\|syslog [tag "TAG"]` | `stderr`, tag `weft` | `WEFT_LOG`, `WEFT_SYSLOG_TAG` | destination; the tag is the syslog program tag, facility `LOG_DAEMON` |
| `log level LEVEL` | `info` | `WEFT_LOG_LEVEL`, `-log-level` | `debug`, `info`, `warn` or `error` |
| **HTTP server** | | | |
| `listen on ADDRESS [port N]` | `127.0.0.1 port 8080` | `WEFT_LISTEN_ADDR`, `-listen` | address weft serves on; `*` is every address |
| `tls certificate "FILE"` / `tls key "FILE"` | — | `WEFT_TLS_CERT_FILE` / `WEFT_TLS_KEY_FILE` | serve HTTPS directly instead of behind a proxy |
| `session timeout DURATION` | `30m` | `WEFT_SESSION_TIMEOUT` | idle expiry, sliding; drives the SPA's auto-logout |
| `no cookie secure` | secure | `WEFT_COOKIE_SECURE` | only for local plain-HTTP dev |
| `trusted proxies { … }` | *(none)* | `WEFT_TRUSTED_PROXIES` (comma-separated) | networks or addresses of reverse proxies whose `X-Forwarded-For` is believed for the login and activation rate limits; without it the header is ignored |

The environment variables keep the names and value formats they had before
(`WEFT_SESSION_TIMEOUT=30m`, `WEFT_COOKIE_SECURE=false`).

### Migrating from weft.toml

Up to 0.9 the configuration was a TOML file. weft no longer reads it at
start and refuses a `-config` path ending in `.toml`. Environment variables
and flags are unchanged. `weft -convert` writes the `weft.conf` for an
existing file:

```sh
weft -convert /etc/weft.toml -convert-secrets /etc/weft.secrets > /etc/weft.conf
chown root:_weft /etc/weft.conf /etc/weft.secrets && chmod 0640 /etc/weft.conf /etc/weft.secrets
weft -n -config /etc/weft.conf
```

- Only settings that differ from the defaults are written, and the comments
  of the TOML file are not carried over.
- The activation secret never goes into `weft.conf`. With `-convert-secrets
  FILE` it is written to that file (which must not exist yet, mode 0600) and
  `weft.conf` includes it; without the flag it is left out and weft says so.
  A configuration that holds the secret must be private, hence the `chmod`.
- weft reads the result back before printing it and refuses to print a file
  that does not mean the same as the original. Unknown keys of the TOML file
  are named on standard error and left out.
- The converter is a migration aid and will be removed in a later release.

The table maps the options for those who would rather rewrite by hand:

| weft.toml | weft.conf |
|---|---|
| `ldap_url = "ldaps://h:636"`, `base_dn = "dc=…"` | `directory "ldaps://h:636" { base "dc=…" }` |
| `directory = "openldap"` | `type openldap` *(in the directory block, as are the following)* |
| `user_id_attr = "cn"` | `naming attribute cn` |
| `tls_mode = "starttls"` | `tls starttls` |
| `ca_cert_file = "/p"` | `ca file "/p"` |
| `insecure_skip_verify = true` | `no tls verify` |
| `allow_plain_bind = true` | `plain bind` |
| `admin_uid = "a"`, `admin_dn = "cn=…"` | `admin uid "a"`, `admin dn "cn=…"` |
| `allow_admin = false` | `no admin login` |
| `admin_can_change_own_password = false` | `no admin password change` |
| `people_ou`, `groups_ou`, `primary_group` | `people ou "…"`, `groups ou "…"`, `primary group "…"` |
| `uid_min = 10000`, `uid_max = 59999` | `uid range 10000 59999` (likewise `gid range`) |
| `home_template`, `default_shell` | `home "…"`, `shell "…"` |
| `mail_attr`, `mail_alias_attr` | `mail attribute "…"`, `mail alias attribute "…"` |
| `user_extra_classes = ["a", "b"]` | `extra classes { a b }` |
| `[[user_attr]]` with `attr`, `label_de`, `label_en`, `required`, `default` | `attribute NAME label de "…" en "…" required default VALUE` *(top level)* |
| `[[user_attr.options]]` with `value`, `label_de`, `label_en` | `option VALUE label de "…" en "…"` inside `attribute NAME { … }` |
| `enable_test_user_generator = true`, `test_user_mail_domain = "d"` | `test users { mail domain "d" }` |
| `bcrypt_cost = 12`, `max_password_length = 72` | `password { bcrypt cost 12`, `max length 72 }` |
| `activation_secret = "…"` | `activation { secret "…" }`, in a private file (see [Activation links](#activation-links)) |
| `activation_link_ttl = "168h"` | `link ttl 7d` *(in the activation block)* |
| `activation_marker_attr = "x"` | `marker attribute x` *(in the activation block)* |
| `sandbox = false` | `no sandbox` |
| `chroot = ""`, `user = ""` | `no chroot`, `no user` |
| `log = "syslog"`, `syslog_tag = "t"` | `log to syslog tag "t"` |
| `log_level = "debug"` | `log level debug` |
| `listen_addr = "127.0.0.1:8080"` | `listen on 127.0.0.1 port 8080` |
| `tls_cert_file`, `tls_key_file` | `tls certificate "…"`, `tls key "…"` |
| `session_timeout = "30m"` | `session timeout 30m` |
| `cookie_secure = false` | `no cookie secure` |
| `trusted_proxies = ["127.0.0.1"]` | `trusted proxies { 127.0.0.1 }` |

The Helm chart's `weft.configToml` value is now `weft.config` and holds a
`weft.conf`.

`-dev` runs against an in-memory fake directory with no LDAP server at all
(admin password from `-dev-rootpw`, default `rootpw`); it is for development,
never for a deployment. Activation links are on in `-dev` with a fixed,
public key unless the activation secret is set, and pending activations are
marked (in `businessCategory` unless `marker attribute` is set), so the
flow can be tried without any setup.

For a same-host deployment, point the directory URL at ldapd's Unix socket —
`directory "ldapi:///var/run/ldapi" { … }` (with `listen on "/var/run/ldapi"` in
`ldapd.conf`). With an `ldapi://` url the connection is local and secured by
filesystem permissions, so `tls`, `ca file`, `no tls verify`
and `plain bind` are all ignored — no TLS or certificates needed.

At startup weft logs the LDAP server URL, the resolved admin bind DN, and (when
enabled) warnings for `no tls verify` / `tls plain` (suppressed for
`ldapi://`). Every HTTP
request is logged as `METHOD /path -> status (duration)` (never bodies or
credentials); unknown `/api` paths return a JSON `{"error":"unbekannter
API-Endpunkt: …"}` so they are distinguishable from a proxy's 404.

### First-run setup

Log in as the admin uid (e.g. `admin`) with the **rootpw** — that works on a
completely empty directory, since the rootdn is synthetic and needs no entry.
weft then checks on that authenticated connection whether `ou=people` exists;
if it does not, the session opens the **setup wizard** instead of the app. One
click creates the base/suffix entry, `ou=people`, `ou=groups` and the default
`users` group — no second password prompt, the session already holds it. The
wizard is idempotent, so it is safe to re-run.

weft never reads the directory anonymously: before login it only checks that
the server accepts a connection. (Up to 0.2.0 the wizard probed `ou=people`
anonymously, which made servers that deny anonymous access — the ACLs
recommended above among them — look permanently unprovisioned, so the wizard
ran again after every successful bootstrap.) Note that `no admin login`
therefore also disables the wizard; provision such a directory before turning
admin login off.

The admin bind DN that weft uses (logged at startup, shown in the wizard) must
equal ldapd's `rootdn`. If your `rootdn` is not `uid=<admin_uid>,ou=people,<base>`,
set `admin dn` in `weft.conf` to match it exactly.

### Local development

```sh
./weft -dev -listen 127.0.0.1:8099      # in-memory fake directory, no LDAP
cd web && npm run dev                    # Vite dev server, proxies /api to :8099
```

In `-dev` mode the admin is `admin` / `rootpw` (override with `-dev-rootpw`).

### Docker

A multi-stage [`Dockerfile`](Dockerfile) builds the SPA and a static binary
into a small Alpine image (~15 MB). Configuration enters the container via
`WEFT_*` environment variables; mount a `weft.conf` and pass `-config` for options
without an env equivalent (e.g. the `attribute` statements). Started as root,
the privsep worker chroots to `/var/empty` and drops to `_weft` as usual; run
the container with a non-root user to skip chroot/privdrop.

[`compose.yml.example`](compose.yml.example) covers three ways to run weft;
copy it to `compose.yaml` first (that copy is gitignored, like `weft.conf`, so
your real network names never land in the repo):

```sh
cp compose.yml.example compose.yaml
```

Profiles only *add* services, so pass the explicit names shown below
(otherwise the default `weft` service also starts and tries to reach networks
you may not have):

- **Your own LDAP infrastructure** (the default `weft` service, no profile):
  configure `./weft.conf` with your real directory URL, base DN, admin DN and
  `directory` (it's gitignored, so real settings never land in the repo), then
  `docker compose up --build weft`. The container joins the external
  `frontend`/`matrix` networks declared at the bottom of `compose.yaml` —
  rename those to whatever your reverse proxy and LDAP stack actually use.
- **Self-contained demo stack**, bundled OpenLDAP, no external infra needed:
  `docker compose --profile demo up --build openldap weft-demo` — open
  http://localhost:8080, log in as `admin` / `adminpw` and run the setup
  wizard. Plain LDAP + plain HTTP — evaluation only.
- **In-memory dev mode**, no LDAP server at all, e.g. to try the bulk-import
  wizard: `docker compose --profile dev up --build weft-dev` — open
  http://localhost:8080, log in as `admin` / `rootpw`. Data lives only in the
  container and is gone on restart.

### Kubernetes

Each release publishes a container image for linux/amd64 and linux/arm64 and
a Helm chart to GHCR:

```sh
helm install weft oci://ghcr.io/isnogudus/charts/weft \
  --set weft.ldapUrl=ldaps://ldap.example.org \
  --set weft.baseDn=dc=example,dc=org \
  --set weft.adminDn=cn=admin,dc=example,dc=org
```

The image alone is `ghcr.io/isnogudus/weft:<version>` (also `:<major>.<minor>`
and `:latest`). Release candidates are published under their full version
only, e.g. `:0.8.0-rc1`, and never move the other two tags. The chart ([`charts/weft`](charts/weft)) runs weft the way a
cluster expects:

- **One replica.** Sessions live in memory, each holding the credentials weft
  re-binds with, so a second pod would not know the first one's logins. A pod
  restart logs everyone out; nothing else is lost, since weft stores nothing
  outside LDAP.
- **Hardened pod.** Non-root (UID 65532), read-only root filesystem, no
  capabilities, no service account token. Not started as root, weft skips
  chroot and privilege drop but keeps its monitor/worker split.
- **Probes.** Readiness follows `/api/healthz`, so the pod drops out of the
  Service while LDAP is unreachable; liveness only checks the port, because
  restarting weft would not bring LDAP back.
- **Configuration.** The `weft` block in [`values.yaml`](charts/weft/values.yaml)
  covers the core settings; `weft.extraEnv` takes any further `WEFT_*`
  variable, `weft.config` a `weft.conf` for what has no variable (the
  `attribute` statements), and `weft.caCert` mounts the LDAP server's CA from
  a Secret or ConfigMap. Config changes roll the pod.
- **Activation links.** `weft.activation.secretName` names an existing Secret
  holding the [the activation secret](#activation-links) (key `secret` unless
  `weft.activation.key` says otherwise); the chart never takes the key as a
  plain value. Create it once with
  `kubectl create secret generic weft-activation --from-literal=secret="$(openssl rand -base64 32)"`.
  `weft.activation.markerAttr` sets
  [`marker attribute`](#pending-activations).
- **Ingress.** Optional (`ingress.enabled`); terminate TLS there, since
  `cookie secure` stays on. Set `weft.trustedProxies` to the Ingress
  controller's pod CIDR (e.g. `["10.244.0.0/16"]`), or the login rate limit
  sees only the controller and all clients share one bucket. Without one, `kubectl port-forward` to the Service
  and open http://localhost:8080/.

## Activation links

Handing out passwords means somebody other than the user has seen them. With
the activation secret set, weft creates users without one:

1. The admin creates the user (or imports a list) and gets an **activation
   link** per user, shown once, to pass on by mail or chat. weft sends nothing
   itself.
2. The user opens the link and presses "Activate account". weft generates a
   password, sets it, and shows it — once. The link is now used up.
3. The user logs in with that password and can replace it with one of their
   own under "Change password".

"Create activation link" in the user details does the same for an existing
user, which makes it the answer to a forgotten password and to an expired
link: the user's current password, or an earlier link, stops working with
that click.

```
# /etc/weft.secrets -- root:_weft, mode 0640
activation {
	secret "…output of: openssl rand -base64 32…"
}
```

```
# /etc/weft.conf
include "/etc/weft.secrets"

activation {
	link ttl 7d   # the default
}
```

`weft -genkey` writes such a file with a fresh secret, so nothing has to be
typed:

```sh
weft -genkey > /etc/weft.secrets
chown root:_weft /etc/weft.secrets && chmod 0640 /etc/weft.secrets
```

`weft -genkey-raw` prints only the value, for a Docker or Kubernetes secret
(`kubectl create secret generic weft-activation --from-literal=secret="$(weft -genkey-raw)"`).
Both print to standard output and nowhere else; weft never generates a
secret on its own at start, and never logs one.

The secret is at least 32 characters long and goes in a quoted string. As
soon as the configuration holds it, weft refuses to start unless every file
it read — `weft.conf` and whatever it includes — is owned by root or by the
user weft is started as and is neither group writable nor accessible by
others (the rule of `check_file_secrecy()` in OpenBSD's daemons). A
configuration without the secret may stay world readable, which is why the
secret gets a file of its own.

In a container the secret comes from the environment instead, which is not
subject to the file check. Either the value itself in
`WEFT_ACTIVATION_SECRET`, or — to keep it out of the environment — the path
of a raw file in `WEFT_ACTIVATION_SECRET_FILE`. Such a file holds nothing but
the value, the way Docker and Kubernetes hand out secrets:

```yaml
services:
  weft:
    environment:
      WEFT_ACTIVATION_SECRET_FILE: /run/secrets/weft_activation
    secrets:
      - weft_activation

secrets:
  weft_activation:
    file: ./weft_activation.secret   # openssl rand -base64 32 > weft_activation.secret
```

weft drops whitespace around the value, such as the final newline, and does
not check the mode of this file, since the container runtime sets it. A
missing or empty file keeps weft from starting, and so does setting both
variables.

Without the activation secret the feature is off: creating a user requires a
password as before, and the UI does not offer links. The startup log says
which mode is active.

### How it works, and what it guarantees

weft keeps no token table and has no service account, so the directory is
the only store. On creation it writes the bcrypt hash of a *derived* value
into `userPassword`:

```
token        = <exp> "." <rand>     exp: Unix seconds, rand: 32 random letters and digits
bindpw       = base64url(HMAC-SHA256(activation_secret, uid "." token))
userPassword = {CRYPT} bcrypt(bindpw)
link         = https://<weft>/activate#uid=<uid>&token=<token>
```

- **The link is not a password.** It carries the token only. Binding with the
  token fails everywhere — at weft's own login and at every other service
  using the directory (Synapse, mail, shell) — because the entry's one bind
  password is derived with a key only weft has. Until activation the account
  is effectively locked.
- **One-time.** Activation binds *as the user* with the derived value and
  replaces `userPassword` with the hash of the new password, over the
  `by self` write access weft requires anyway — no new ACL. After that the
  derived value no longer binds, and neither does a second click. Where that
  rule is missing, the directory accepts the link's bind and refuses the
  write: the page then says that the directory did not let the account set
  its password, the log names the rule, and the link stays good.
- **The admin never knows the password.** It is generated on activation and
  shown to whoever opened the link.
- **Expiry is tamper-proof.** The expiry is part of the token and therefore
  of the derivation: change it in the link and the bind fails. Past the
  expiry weft refuses to derive, and nobody else can.
- **Opening the link does nothing.** uid and token sit in the URL fragment,
  which browsers do not send: the token appears in no access log, proxy log
  or referer, and mail scanners and link previews that fetch the URL cannot
  use it up. Only the button sends the request.
- **No user enumeration.** An unknown uid, a wrong token and a used-up link
  get the same answer; activation attempts are rate-limited per client IP,
  separately from logins.

### Pending activations

A pending account and an activated one look the same in the directory: both
hold a password hash. So that the user list can show who has not activated
yet — the first question after importing thirty people — weft can note an
outstanding link in the user's entry:

```
activation {
	marker attribute businessCategory
}
```

```
businessCategory: weft-activation:2026-12-06T00:00:00Z
```

The value is the link's expiry and nothing else: no token, no part of the
link. Reading it tells only that the account has not been activated. With
the option set, the user list marks such users ("not activated" / "link
expired") and counts them. The filter buttons above the list — "Not
activated", "Link expired", next to "Locked" — show only them, with a column
saying until when each link is good; the user details say the same.

When the user redeems the link, the value changes to the time that happened,
signed by weft:

```
businessCategory: weft-activated:2026-12-02T11:04:31Z:9f2c41d07a6e5b3c8d1f0a2b4c6e8f10
```

The user details then read "activated on …", which is what to look at when
someone says the activation did not work. The note stays through later
password changes and is replaced by a new link.

The last part is a MAC over the uid and the time, keyed from
the activation secret. weft shows an activation time only if it fits, so a
user — who may write the attribute — can remove the note or put back an
earlier one of their own, but cannot make up a time or copy someone else's.
Three things follow from the signature:

- A rename through weft signs the note for the new uid. A rename done
  elsewhere leaves a note that no longer fits, and no time is shown.
- Changing the activation secret makes every existing note unverifiable: the
  activation times disappear from the user details.
- Several weft instances in front of one directory need the same secret to
  show each other's notes, as they do for the links.

- **Written** by the admin when a link is issued, on creation, import or
  "Create activation link".
- **Turned into the activation time** by the user, in the same modify that
  sets their password on activation.
- **Removed** by the admin when a password is set through weft for a pending
  account: nobody redeemed a link, so no activation is noted. A new link
  replaces whatever was there.
- **Display only.** Whether a link works is decided by `userPassword` and the
  link's own expiry. The marker never is consulted for that. A missing
  activation time proves nothing either: the user can remove the note.
  weft's log has the event (`activation: uid "alice" activated`) from the
  server's side.

Pick an attribute that the user entries' object classes allow (with weft's
`inetOrgPerson` entries e.g. `businessCategory` or `employeeType`), that
takes more than one value if anything else is stored in it — weft only ever
touches its own `weft-activation:` / `weft-activated:` value — and that no other service uses or
displays. It must not be one weft manages itself or one configured as an `attribute`.

**The directory needs one more rule**: users must be able to write that
attribute in their own entry, next to `userPassword`.

ldapd (`ldapd.conf`, inside the namespace):

```
allow write access to subtree "ou=people,dc=example,dc=org" attribute businessCategory by self
```

OpenLDAP (before the catch-all `to *` rule):

```
olcAccess: {1}to attrs=businessCategory
  by self write
  by users read
  by * none
```

In `slapd.conf` that is `access to attrs=businessCategory`, followed by the
same `by` lines.

Without the rule activation still works: weft sets the password alone, logs
a warning naming the attribute, and the marker stays behind until the admin
sets a password or issues a new link. A user who cannot read their own entry
at all leaves the marker behind too, with a warning of its own. One who can
write the attribute but not read it still notes the activation; a password
change of a pending account then leaves the marker without a warning. The
rule lets a user put anything into that one attribute of their own entry,
which is why it should be one nothing else relies on.

The marker follows what goes through weft. A password set with another tool
(`ldappasswd`, `ldapmodify`) kills the link but leaves the marker, so the
account keeps showing as not activated until it is touched in weft. Links
issued before the option was set, or by weft 0.6.0, carry no marker and are
not shown; they keep working.

### Operating notes

- **The key is configuration, not state.** Nothing grows, nothing needs a
  backup. Changing the activation secret invalidates every link not yet
  redeemed — the one way to kill all open links at once — and touches no
  activated account, whose password does not depend on the key.
- Several weft instances in front of one directory need the same key;
  otherwise only the issuing instance can redeem a link.
- Links are built from the address the admin's browser has open
  (`window.location.origin`). Issue them through the public address, not an
  internal hostname or a port-forward.
- Behind a reverse proxy set `trusted proxies`, or all clients share one
  activation rate-limit bucket.
- An expired, unredeemed link leaves an account nobody can log in to, until
  the admin issues a new link, sets a password or deletes the user. weft does
  not clean such accounts up by itself — it has no service account to do
  that with. With [`marker attribute`](#pending-activations) the user
  list shows them as "link expired", and an "Expired links (n)" button opens
  them all in one dialog: tick the ones meant, then issue new links (offered
  once as `weft-activation-links.csv`, like after an import) or delete the
  accounts. [Locked](#locking-accounts) accounts are listed there but left
  alone, since a new link would unlock them. Expiry is weft's decision: the directory still holds the
  hash of the link's bind password, which only someone with both the link and
  the activation secret could compute. Issuing a new link, setting a password
  or changing the secret makes the old link worthless for good.
- **Renaming a user invalidates their outstanding link**, because the uid is
  part of what the link's bind password is derived from. With
  `marker attribute` weft knows about the link and issues a new one for
  the new uid, which the rename dialog shows. Without it weft cannot know:
  the dialog says so beforehand, and the admin has to issue a new link.
- The admin uid gets no activation link, and neither does a uid outside
  weft's own naming rules.

The design, with the alternatives that were rejected, is written up in
[`docs/activation-link-concept.md`](docs/activation-link-concept.md).

## Security

- TLS to the LDAP server is enforced whenever credentials are sent (`plain`
  requires an explicit dev opt-in).
- Sessions are server-side; the opaque id is an `HttpOnly; Secure; SameSite=Strict`
  cookie. Bind credentials live only in server memory, never in the cookie, never
  logged.
- CSRF: a synchronizer token (returned by `/login` and `/me`, echoed in the
  `X-CSRF-Token` header) is required on all state-changing requests.
- Login is rate-limited per client IP. `X-Forwarded-For` is only honoured when
  the connection comes from one of the `trusted proxies`, and then read from
  the right (the rightmost address that is not itself a trusted proxy), so a
  client cannot pick its own rate-limit bucket. Sessions expire after `session timeout`
  of inactivity (server-side, sliding); the SPA switches to the login view when a
  session expires.
- `no admin login` runs a self-service-only instance: the admin uid cannot
  log in at all (no management UI). The active mode is logged at startup.
- **No anonymous bind required.** weft never binds or searches anonymously: the
  bind DN is built directly from the login name (no search-then-bind), every
  request re-binds with the session's credentials, and the health check only
  opens/closes the connection without binding. Empty passwords are rejected
  before the bind, so "unauthenticated bind" (DN + empty password) cannot fake a
  login. The directory server may therefore disallow anonymous access entirely,
  as hardening guides (e.g. BSI IT-Grundschutz) recommend — for OpenLDAP:
  `olcDisallows: bind_anon` plus `olcRequires: authc`. The `by anonymous auth`
  ACL rule (see [OpenLDAP](#openldap)) stays compatible: it only permits the
  password check during the bind operation itself, not anonymous reads.
- Passwords are hashed client-side (bcrypt) before `userPassword` is written;
  inputs longer than 72 bytes are rejected (bcrypt truncation).
- **Generated passwords** ("Vorschlagen", bulk import, activation) are random
  and easy to type, e.g. `k3pa.7xmq.e2tn`: 12 characters from lowercase letters
  and digits, at least one of each, 60 bits of entropy -- ample behind bcrypt.
  The dots are part of the password. There are no uppercase letters, no easily
  confused `l` and `o`, and no `y`/`z`, which QWERTY and QWERTZ keyboards swap.
  They are produced on the server with `crypto/rand`; responses carrying one
  (or an activation token) are sent with `Cache-Control: no-store`.
- **Activation links** cannot be used to bind, are one-time, and expire; see
  [Activation links](#activation-links). `POST /api/activate` is the one
  state-changing endpoint that works without a session: the token is the
  proof, and it is rate-limited per client IP.
- **Password hashes are opaque to weft.** It never reads `userPassword` to
  display, compare or verify it; only the directory server verifies it, on
  bind. It is read in two places, both as the admin (the rootdn): the uid
  rename on ldapd, which has no ModifyDN and copies the value verbatim into
  the new entry, and the [account lock](#locking-accounts), which rewrites
  the value in place and tells from it whether an account is locked — so the
  admin's user list asks the server for `userPassword` along with the other
  attributes. No hash leaves weft: the API reports `locked` and nothing
  else. That keeps the `by self =w` ACL sufficient. Apart from the lock weft
  does not restore an entry's previous `userPassword` value. Where it puts
  an old password back, it hashes the plaintext again, so e.g. an `{SSHA}`
  value becomes `{CRYPT}$2b$…` for the same password.
- Certificate verification can be skipped for a self-signed LDAP server via
  `no tls verify` / `-insecure` (a startup warning is logged); prefer
  pinning the CA with `ca file`.

### Sandboxing

Every non-`-dev` run on Unix uses **privilege separation** (a monitor/worker
process split, below). Confinement happens **after** each process has read every
file it needs (config, CA bundle / system trust store, TLS keypair) and opened
its socket — the last step before serving, so nothing is read once the
filesystem and syscalls are restricted:

- When **started as root**, the worker `chroot(2)`s to `chroot` (default
  `/var/empty`) and drops privileges to `user`/`group` (default `_weft`) — on
  Linux, macOS, FreeBSD and the BSDs. Without root those steps are skipped (the
  process split still applies).
- On **OpenBSD**, `pledge(2)`/`unveil(2)` additionally restrict each process to
  the minimal syscalls and paths it needs (see below).

The rc.d script starts weft as root so it can drop privileges itself (see
[`contrib/weft.rc`](contrib/weft.rc)). Controlled by `sandbox` / `chroot` /
`user` / `group`; `no sandbox` keeps the process split but turns the
chroot/privdrop/pledge/unveil off. No-op on non-Unix platforms.

### Privilege separation (privsep)

privsep is the process model for **every non-`-dev` run** on Unix; weft runs as
two processes, in the style of OpenBSD daemons. (`-dev` uses the in-memory fake
and stays single-process.)

- A small **privileged monitor** opens connections to the LDAP server — DNS +
  `connect`, for TCP *or* the ldapi Unix socket — and passes the connected file
  descriptors to the worker over a `socketpair` using `SCM_RIGHTS`. It parses no
  request data. On OpenBSD it is pledged to `stdio rpath inet dns unix sendfd`
  and its filesystem view is restricted with `unveil(2)` to just the paths it
  actually opens — `/etc/resolv.conf`/`/etc/hosts` (DNS), the ldapi socket, and
  `/dev/log` (syslog) — then locked. It stops the worker by closing a shutdown
  pipe (not `kill(2)`), so it needs no `proc` promise; if the monitor dies the
  pipe closes too, so the worker is never orphaned.
- An unprivileged **worker** (re-exec'd, `chroot`ed to `/var/empty`, dropped to
  `_weft`) serves HTTP and the JSON API and speaks LDAP over the descriptors it
  receives. It never needs DNS, the ldapi socket, or any filesystem, so the
  `/var/empty` chroot holds for **every** transport — hostname or ldapi included.
  On OpenBSD it is pledged to `stdio inet recvfd`.

Because the monitor re-dials on demand, idle-dropped connections recover (unlike
a static pre-opened pool). fd passing is a portable Unix mechanism, so privsep
works on Linux/macOS/FreeBSD too — only the `pledge`/`unveil` layer is
OpenBSD-specific.

## Deploy on OpenBSD

1. Configure `ldapd` — see [`contrib/ldapd.conf.example`](contrib/ldapd.conf.example)
   for the schema includes, the `rootdn`/`rootpw`, and the exact ACLs (hide
   `userPassword` on read, allow read, allow bind, allow `by self` password
   write). Reload with `rcctl reload ldapd`.
2. Create the service user and install the binary/config. weft starts as root
   and drops to `_weft` itself, so the config is owned by root:
   ```sh
   useradd -d /var/empty -s /sbin/nologin -L daemon _weft
   install -o root -g bin  -m 0555 weft.openbsd-amd64 /usr/local/bin/weft
   install -o root -g _weft -m 0640 weft.conf /etc/weft.conf
   ```
3. Install the rc.d script [`contrib/weft.rc`](contrib/weft.rc) as
   `/etc/rc.d/weft`, then `rcctl enable weft && rcctl start weft`. weft chroots
   to `/var/empty` and drops to `_weft` after startup (see
   [Sandboxing](#sandboxing); `no sandbox` opts out).
4. Terminate TLS in front of weft with `relayd` (or `httpd`) — see
   [`contrib/relayd.conf.example`](contrib/relayd.conf.example). weft listens on
   `127.0.0.1:8080`; the proxy forwards the real client IP via
   `X-Forwarded-For`, and `trusted proxies { 127.0.0.1 }` in `weft.conf`
   tells weft to believe it, so the login rate limit keys on each client
   instead of on the proxy. (For a standalone
   setup without a proxy, set `tls certificate` and `tls key` in `weft.conf`.)
   The example also carries a commented-out `check http "/api/healthz" code 200`
   — useful with more than one weft host, but see the note there before enabling
   it on a single-host table (weft's own error page is friendlier than relayd's).
5. Point your monitoring at [`/api/healthz`](#health-check): `200` while weft
   can reach the directory, `503` while it cannot.

Under a supervisor instead of rc.d — e.g. **runit** — use
[`contrib/runit/`](contrib/runit/): a `run` script that `exec`s weft as root in
the foreground (weft re-execs the chrooted worker itself), plus a `log/run` that
captures the logs with `svlogd`.

## Logging

weft logs to **stderr** (Go's standard logger — no syslog, no log file of its
own), one line per request and for lifecycle events, so the process supervisor
owns log capture and rotation:

- **runit:** the example `run` does `exec 2>&1` and the `log/run` service runs
  `svlogd -tt /var/log/weft` → timestamped, rotated logs in `/var/log/weft`.
- **OpenBSD `rc.d`:** stderr is not captured by default. Either run weft under a
  supervisor, or set `log to syslog`.

Set `log to syslog` (the syslog tag defaults to `weft`, facility `LOG_DAEMON`) to
write to the local syslog instead. Under privsep this is done right: the
**non-chrooted monitor owns the syslog connection** — it reconnects across
`syslogd` restarts (and falls back to stderr while syslog is unreachable) — and
**forwards the chrooted worker's log lines** to it (the worker can't reach
`/dev/log` from `/var/empty`, so it logs to stderr, which the monitor captures).

`log level` sets how much is logged; it is independent of `log`, which only
picks the destination. Default `info`:

| Level | What it adds | Typical use |
|---|---|---|
| `debug` | one line per LDAP operation: dial, bind DN, search base/filter/result count, add/modify/delete DN | diagnosing directory problems |
| `info` | lifecycle events and one line per HTTP request | the default |
| `warn` | only problems — **no access log** | quiet production |
| `error` | only failures | very quiet |

```sh
./weft -config weft.conf -log-level debug     # or WEFT_LOG_LEVEL=debug
```

Debug lines never contain credentials: `userPassword` is written pre-hashed and
never logged, and a modify logs its attribute *names*, not their values. They do
contain DNs and search filters — that is the point of the level, but it is also
why `debug` is not a level to leave on. Under privilege separation both
processes resolve the same level (the worker is re-exec'd with the same argv and
environment), so LDAP debug lines from the worker appear in the same stream.

Towards syslog the level also picks the severity (`LOG_DEBUG`/`LOG_INFO`/
`LOG_WARNING`/`LOG_ERR`), so `syslog.conf` can filter on it. On stderr, `info`
lines are unprefixed and the others carry `debug: ` / `warning: ` / `error: `.

Credentials and password material are never logged. All logs — monitor and
worker — end up in one stream.

## Health check

`GET /api/healthz` is the probe for supervisors, container runtimes and
monitoring. It reports whether weft can reach the directory server:

```
$ curl -s -o /dev/null -w '%{http_code}\n' http://127.0.0.1:8080/api/healthz
200                       # 503 while the LDAP server is unreachable
```

```json
{"status":"ok","ldap":"up"}
```

- **Key on the status code**, not the body: `200` healthy, `503` degraded.
- The body says nothing else on purpose — no admin DN, no LDAP address, no
  error text. The endpoint is unauthenticated; the reason for a failure is
  logged server-side (at `warn`) instead.
- The probe is a connect and disconnect, no bind and no search, so it needs no
  credentials and no anonymous access, and it does not depend on the
  directory's ACLs.
- Results are cached for two seconds and shared with the SPA's
  `/setup/status` call, so polling every few seconds does not mean one LDAP
  connection per request. Concurrent probes coalesce into one dial.

The Docker image ships a matching `HEALTHCHECK`, so `docker ps` /
`docker compose ps` show healthy/unhealthy out of the box. Override it if you
serve HTTPS directly (`tls certificate`) or listen on another port — the
built-in check hardcodes `http://127.0.0.1:8080/api/healthz`.

## API sketch

All under `/api`, JSON. Writes require the CSRF header.

```
POST /login            POST /logout           GET /me
GET  /me/profile       GET  /me/groups        POST /me/password
GET  /healthz          GET  /setup/status     GET /meta
POST /setup/bootstrap
GET/POST /users        GET/PUT/DELETE /users/{uid}
POST /users/{uid}/password    POST /users/{uid}/rename    GET /users/{uid}/groups
POST /users/{uid}/activation  GET  /password/suggest      POST /activate
POST /users/{uid}/lock        POST /users/{uid}/unlock
POST /users/import            POST /users/lookup
GET/POST /groups       DELETE /groups/{cn}
POST /groups/{cn}/members     DELETE /groups/{cn}/members/{uid}
```

`/users*`, `/groups*`, `/password/suggest` and `/setup/bootstrap` are
admin-only; `/me*` is available to every authenticated user. Besides `/login`,
the unauthenticated endpoints are `GET /setup/status` — reachability plus the
admin identity and weft's version for the login screen,
`{ reachable, adminUid, adminDn, version }`, nothing about the directory's
contents —, `GET /healthz` (see below) and
`POST /activate`.

`POST /users` (and each row of `POST /users/import`) takes `password` as
optional. Without it the answer carries what weft issued instead:
`activation: { token, expires }` for a user pending activation, or `password`
when the request set `generatePassword: true`. Without the activation secret, a
request with neither is a 400, as before. Neither value is stored in the
clear; it is in that response or nowhere. `POST /users/{uid}/activation`
issues a new link for an existing user (`{ token, expires }`) and invalidates
the current password. `POST /users/{uid}/rename` (`{ newUid }`) answers
`{ ok, activation }` with a replacement when the rename invalidated an
outstanding link weft knew of, or `{ ok, activationLost: true }` when it
could not issue one; it answers `403` for the admin's own entry and `409`
when `newUid` is the admin uid. The link is `<origin>/activate#uid=<uid>&token=<token>`;
building it is the client's job, since only the browser knows weft's public
address.

`POST /activate` takes `{ uid, token }` and answers `{ uid, password }` once;
`401` for a link that is invalid, used up or for an unknown uid (one message
for all three), `410` for an expired one, `429` when rate-limited, `404`
without the activation secret.

`POST /users/{uid}/lock` and `POST /users/{uid}/unlock` take no body and
answer `{ ok }`; both are idempotent. Locking answers `403` for the admin's
own entry and `409` for an account without a password or with one in a
format weft does not lock. A locked user carries `locked: true`.

`GET /users` supports `q` (search term), `page` (1-based, default 1) and
`pageSize` (default 25, max 200), returning
`{ users, total, page, pageSize, counts }`. `all=1` returns every match in one
answer instead of a page — every request reads all users from the directory
whatever page it asks for, so a client that needs them all should ask once.
A client that only needs to know whether certain names are taken should not
ask for all users at all: `POST /users/lookup` takes
`{ uids, uidPrefixes, mails, uidNumbers }` (up to 2000 keys) and returns
`{ users }`, everyone matching at least one of them. The directory is searched
for exactly these values; `mails` matches primary addresses and aliases. The
import wizard uses it to find collisions before its review, as long as it has
at most 400 values to ask about; a larger import reads the list once with
`all=1`, which a directory without an index on uid and mail answers faster
than hundreds of search terms.
`counts` is
`{ pending, expired, locked }` over everything `q` matches, whatever status
filter narrows the page. `locked=1` lists locked accounts only.
With `marker attribute`, a user whose activation link is outstanding
carries `pendingActivation: { expires, expired }`, one who redeemed a link
`activatedAt`, `pending=1` narrows the
list to those users, `pending=expired` to those whose link has run out, and
`GET /meta` says `activationMarker: true`.
LDAP has no offset-based pagination, so the term-filtered result set is
fetched and sorted in full on every request; only the requested page is sent
to the browser (see `internal/directory/ldapclient.ListUsers`).

## Project layout

```
cmd/weft            main: flags, config, wiring, HTTP server
internal/config     weft.conf + env + flags, defaults, DN templates
internal/directory  the Directory/Conn abstraction + sentinel errors
  ├── ldapclient    go-ldap/v3 implementation (flavors: ldapd, openldap)
  └── fake          in-memory implementation for tests and -dev
internal/idalloc    pure next-free-number allocation
internal/password   bcrypt -> {CRYPT}, password generator
internal/service    validation, hashing, id allocation, activation links, bootstrap
internal/server     sessions, CSRF, rate limit, JSON handlers, SPA serving
web                 Svelte 5 SPA (Vite) + embed.go
charts/weft         Helm chart (Kubernetes)
contrib             ldapd.conf / relayd.conf / rc.d examples
```

## Testing

`make test` runs everything against the Fake directory — no OpenBSD or ldapd
required. The Fake mirrors ldapd's authorization (admin writes all, users write
only their own entry) and verifies binds against the stored bcrypt hash, so the
HTTP integration tests exercise realistic auth flows. For true integration
testing, ldapd is OpenBSD-only; run a VM (e.g. via `vmd`) or test against the
binary in an OpenBSD CI runner.

## License

MIT — see [LICENSE](LICENSE).
