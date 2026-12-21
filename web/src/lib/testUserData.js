// Synthetic test-user data (gated by config.TestUserGenerator /
// meta.testUserGenerator). The bulk import wizard generates whole blocks with
// generateTestUsers(), in the row shape rowsToFields() produces, so they feed
// straight into the review/collision/commit pipeline in importModel.js. The
// "new user" dialog fills a single form from the same pieces: testUserUid(),
// nextTestUserNumber() and testUserExtra().
//
// Ported from the admin's own ldap.py block-generator script: same naming
// scheme (givenname_s000, zero-padded) and the same flavor of made-up
// German police-themed test data (no real people, places tied to real
// addresses, or real organizations).

// https://de.wikipedia.org/wiki/Liste_fiktiver_deutscher_Ortsnamen -- fictional
// German place names, safe to use as filler "Dienstort" values.
const LOCALITIES = [
  'Alpenfestung', 'Apfelsdorf', 'Barbarswila', 'Bärstadt', 'Bichelheim', 'Büttenwarder',
  'Deekelsen', 'Dusterstadt', 'Entepfuhl', 'Eulenberg', 'Eulenstein', 'Falkenheim',
  'Fingen', 'Finsdorf', 'Fortzenheim', 'Germelshausen', 'Grievow', 'Güllen',
  'Hintertupfingen', 'Hindafing', 'Hengasch', 'Hinterschlag', 'Hunsum', 'Isenstadt',
  'Kälberfurtz', 'Kalmüsel', 'Kana', 'Kanzheim', 'Klein-Beken', 'Kleinstadt',
  'Küblach', 'Kugelstadt', 'Lansing', 'Lastrum', 'Mägdeflecken', 'Meuchelbeck',
  'Mitkau', 'Mügli am See', 'Müglisee', 'Neu-Schaffrath', 'Neustadt',
  'Niederkaltenkirchen', 'Philippsburg', 'Plattengülle', 'Reichenberg', 'Reinöd',
  'Rossitz', 'Ruch', 'Schabbach', 'Schriedingen', 'Schwanitz', 'Seebühl am Bühlsee',
  'Seldwyla', 'Sieghartsweiler', 'Stenkelfeld', 'Tassing', 'Uhlenbusch', 'Utzbach',
  'Unterleuten', 'Volpe', 'Wahlheim', 'Waldau', 'Waldhagen', 'Waldsee', 'Warwand',
  'Weinberg', 'Weissnichtwo', 'Weißfischhausen', 'Wulfburg',
]

const STATES = [
  'Baden-Württemberg', 'Bayern', 'Berlin', 'Brandenburg', 'Bremen', 'Hamburg', 'Hessen',
  'Mecklenburg-Vorpommern', 'Niedersachsen', 'Nordrhein-Westfalen', 'Rheinland-Pfalz',
  'Saarland', 'Sachsen', 'Sachsen-Anhalt', 'Schleswig-Holstein', 'Thüringen',
]

// A handful of real German area codes, just for a plausible-looking fake
// phone number -- not tied to any real subscriber.
const PHONE_AREAS = ['30', '69', '40', '221', '89']

const POLICE_UNITS = ['Polizeiinspektion', 'Polizeistation', 'Polizeikommissariat', 'Polizeidirektion']
const EMPLOYEE_TYPES = ['Schutzpolizei', 'Bereitschaftspolizei', 'Kriminalpolizei']

const TRANSLIT = { ä: 'ae', ö: 'oe', ü: 'ue', ß: 'ss' }

// asciify lowercases and transliterates German umlauts/ß so the result is a
// safe uid component (matches UID_PATTERN's charset once combined and padded).
function asciify(s) {
  return String(s ?? '')
    .toLowerCase()
    .replace(/[äöüß]/g, (c) => TRANSLIT[c])
    .normalize('NFD')
    .replace(/\p{Diacritic}/gu, '')
    .replace(/[^a-z0-9]/g, '')
}

const pick = (arr) => arr[Math.floor(Math.random() * arr.length)]
const digits = (n) => String(Math.floor(Math.random() * 10 ** n)).padStart(n, '0')

// testUserUidPrefix is what all test users of one name share: "anna_m" for
// Anna Müller. The running number follows it.
export function testUserUidPrefix(givenName, sn) {
  return `${asciify(givenName)}_${asciify(sn)[0] || 'x'}`
}

// testUserUid names test user number n: "<givenname>_<s><n padded to 3
// digits>", e.g. "anna_m007".
export function testUserUid(givenName, sn, n = 0) {
  return testUserUidPrefix(givenName, sn) + String(n).padStart(3, '0')
}

// nextTestUserNumber returns the number after the highest one already taken
// among uids for this name, or 0 if there is none. Gaps are not reused: a
// number that was in use once stays retired.
export function nextTestUserNumber(givenName, sn, uids) {
  const prefix = testUserUidPrefix(givenName, sn)
  let next = 0
  for (const uid of uids) {
    if (!uid.startsWith(prefix)) continue
    const rest = uid.slice(prefix.length)
    if (/^\d{3,}$/.test(rest)) next = Math.max(next, Number(rest) + 1)
  }
  return next
}

// testUserExtra makes up values for the extra attributes the generator knows
// (st, l, o, ou, departmentNumber, title, telephoneNumber), limited to the
// ones actually configured (userAttrs, from /api/meta). An attribute with
// configured options gets one of those, since nothing else would be accepted.
export function testUserExtra(userAttrs = []) {
  const makers = {
    st: () => pick(STATES),
    l: () => pick(LOCALITIES),
    o: () => `${pick(POLICE_UNITS)} ${pick(LOCALITIES)} ${1 + Math.floor(Math.random() * 9)}`,
    ou: () => `${pick(POLICE_UNITS)} ${pick(LOCALITIES)}`,
    departmentNumber: () => `Dezernat ${1 + Math.floor(Math.random() * 9)}`,
    title: () => pick(EMPLOYEE_TYPES),
    telephoneNumber: () => `+49 ${pick(PHONE_AREAS)} ${digits(4)}`,
  }
  const extra = {}
  for (const a of userAttrs) {
    if (!makers[a.attr]) continue
    extra[a.attr] = a.options?.length ? pick(a.options).value : makers[a.attr]()
  }
  return extra
}

// testUserMailDomain is the test domain of a German state: its name as a DNS
// label in front of the configured parent domain (test users mail domain), so
// "Baden-Württemberg" and "example.org" give "baden-wuerttemberg.example.org".
// Without a usable state name it picks a state.
export function testUserMailDomain(state, parentDomain) {
  const label = (s) => String(s ?? '')
    .toLowerCase()
    .replace(/[äöüß]/g, (c) => TRANSLIT[c])
    .normalize('NFD')
    .replace(/\p{Diacritic}/gu, '')
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
  return `${label(state) || label(pick(STATES))}.${parentDomain}`
}

// testUserMail is a test user's address in the given domain:
// "anna.mueller@bayern.example.org".
export function testUserMail(givenName, sn, domain) {
  return `${asciify(givenName)}.${asciify(sn)}@${domain}`
}

// generateTestUsers builds `count` synthetic rows named
// "<givenname>_<n><start+i padded to 3 digits>" (e.g. "anna_m000",
// "anna_m001", ...), in the shape rowsToFields() produces. Only the extra
// attributes actually configured (per userAttrs, from /api/meta) are filled;
// everything else is left for the admin to edit in the review table.
// Mail: with mailDomain every row gets an address in that one domain; without
// it, and with mailParentDomain (config: test users mail domain), each row gets
// one in the test domain of its state; with neither, none. password is optional --
// blank leaves each row's password empty, so the server generates a unique
// one per row during the import (test users never get activation links); a
// non-blank value is used for every row instead (a uniform password for the
// whole batch).
export function generateTestUsers({ givenName, sn, start = 0, count = 20, mailDomain = '', mailParentDomain = '', password = '', userAttrs = [] }) {
  const rows = []
  for (let i = start; i < start + count; i++) {
    const extra = testUserExtra(userAttrs)
    const domain = mailDomain || (mailParentDomain && testUserMailDomain(extra.st, mailParentDomain))
    rows.push({
      uid: testUserUid(givenName, sn, i),
      givenName,
      sn,
      cn: '',
      displayName: '',
      mail: domain ? testUserMail(givenName, sn, domain) : '',
      aliases: [],
      extra,
      password,
    })
  }
  return rows
}
