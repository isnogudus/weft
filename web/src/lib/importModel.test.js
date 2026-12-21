import { describe, expect, it } from 'vitest'
import {
  UID_PATTERN, autoMap, buildContext, deriveUid, detectHeaderRow, lookupKeys,
  applyExtraDefaults, normalizeHeader, resolveUids, rowsToFields, toRowPayload, uidLookupPrefix, validateRow,
} from './importModel.js'

const userAttrs = [
  { attr: 'st', labelDe: 'Bundesland', labelEn: 'State' },
  { attr: 'ou', labelDe: 'Dienststelle', labelEn: 'Department' },
  { attr: 'telephoneNumber', labelDe: 'Telefon', labelEn: 'Phone' },
  { attr: 'funkrufname', labelDe: 'Funkrufname', labelEn: 'Call sign' },
]

describe('normalizeHeader', () => {
  it('strips diacritics and separators', () => {
    expect(normalizeHeader(' E-Mail-Adresse ')).toBe('emailadresse')
    expect(normalizeHeader('Landes- / Bundesbehörde')).toBe('landesbundesbehorde')
    expect(normalizeHeader('Einheit / Fachbereich')).toBe('einheitfachbereich')
    expect(normalizeHeader('Straße')).toBe('strasse')
  })
})

describe('autoMap', () => {
  it('maps the German template headers', () => {
    const headers = ['Nr.', 'Bundesland', 'Dienststelle', 'Nachname', 'Vorname',
      'Telefon', 'E-Mail-Adresse', 'Alias', 'Funkrufname', 'Username', 'Passwort']
    expect(autoMap(headers, userAttrs)).toEqual([
      '', 'extra:st', 'extra:ou', 'sn', 'givenName',
      'extra:telephoneNumber', 'mail', 'aliases', 'extra:funkrufname', 'uid', 'password',
    ])
  })
  it('claims each target once and ignores unknown headers', () => {
    expect(autoMap(['uid', 'Benutzername', 'Blume'], [])).toEqual(['uid', '', ''])
  })
  it('drops extra targets that are not configured', () => {
    expect(autoMap(['Bundesland'], [])).toEqual([''])
  })
})

describe('detectHeaderRow', () => {
  it('skips a group band above the real header', () => {
    const rows = [
      ['', 'Verpflichtende Angaben', '', ''],
      ['Nr.', 'Nachname', 'Vorname', 'Username'],
      ['1', 'Müller', 'Anna', 'amueller'],
    ]
    expect(detectHeaderRow(rows, userAttrs)).toBe(1)
  })
})

function ctxFor(fields, existing = [], opts = {}) {
  const meta = { uidMin: 10000, uidMax: 10999, maxPasswordLength: 72, userAttrs }
  return buildContext(meta, existing, [], fields, opts)
}

describe('validateRow', () => {
  const base = { uid: 'anna', sn: 'Müller', givenName: 'Anna', extra: { st: 'NI', ou: 'X', telephoneNumber: '1', funkrufname: 'f' } }

  it('accepts a valid row and derives cn', () => {
    const ctx = ctxFor([base])
    expect(validateRow(base, ctx)).toEqual({ level: 'ok', errors: {} })
  })
  it('rejects a bad uid and duplicates within the file', () => {
    const dup = [{ ...base }, { ...base }]
    const ctx = ctxFor(dup)
    expect(validateRow(dup[0], ctx).errors.uid).toMatch(/doppelt/)
    expect(validateRow({ ...base, uid: 'Über!' }, ctxFor([base])).errors.uid).toMatch(/ungültige/)
  })
  it('flags an existing uid as conflict, not invalid', () => {
    const ctx = ctxFor([base], [{ uid: 'anna' }])
    expect(validateRow(base, ctx).level).toBe('conflict')
  })
  it('checks mail syntax, file duplicates and directory duplicates', () => {
    const withMail = { ...base, mail: 'a@b.co' }
    expect(validateRow({ ...base, mail: 'nope' }, ctxFor([base])).errors.mail).toBeTruthy()
    const ctx = ctxFor([withMail], [{ uid: 'x', mail: { mail: 'A@B.co' } }])
    expect(validateRow(withMail, ctx).errors.mail).toMatch(/gehört bereits x/)
  })

  it('treats an existing uid with a DIFFERENT mail as a decision, not a skip', () => {
    const existing = [{ uid: 'luise.mueller', mail: { mail: 'luise.mueller@x.de' } }]
    // Explicit username collides, but the mail says: probably another person.
    const other = { uid: 'luise.mueller', sn: 'Müller', givenName: 'Luise', mail: 'luise.m2@x.de', extra: {} }
    const res = validateRow(other, ctxFor([other], existing), { index: 0 })
    expect(res.level).toBe('invalid') // must be resolved, NOT silently skipped
    expect(res.errors.uid).toMatch(/andere Person/)
    expect(res.errors.mail).toMatch(/weicht von der Mail im Verzeichnis ab/)

    // Same mail -> same person -> skip as exists.
    const same = { ...other, mail: 'Luise.Mueller@x.de' }
    expect(validateRow(same, ctxFor([same], existing), { index: 0 }).level).toBe('conflict')

    // No mail to compare -> benefit of the doubt, skip as exists.
    const noMail = { ...other, mail: '' }
    expect(validateRow(noMail, ctxFor([noMail], existing), { index: 0 }).level).toBe('conflict')
  })
  it('checks uidNumber range and collisions', () => {
    expect(validateRow({ ...base, uidNumber: '99' }, ctxFor([base])).errors.uidNumber).toBeTruthy()
    const ctx = ctxFor([base], [{ uid: 'x', posix: { uidNumber: 10005 } }])
    expect(validateRow({ ...base, uidNumber: '10005' }, ctx).errors.uidNumber).toMatch(/vergeben/)
  })
  it('enforces required extra attributes and the password byte length', () => {
    const required = [{ attr: 'st', labelDe: 'Bundesland', labelEn: 'State', required: true }]
    const meta = { maxPasswordLength: 72, userAttrs: required }
    const f = { uid: 'anna', sn: 'M', extra: {} }
    const ctx = buildContext(meta, [], [], [f])
    expect(validateRow(f, ctx).errors['extra:st']).toBeTruthy()
    const long = { uid: 'anna', sn: 'M', password: 'ü'.repeat(40), extra: { st: 'NI' } }
    expect(validateRow(long, buildContext(meta, [], [], [long])).errors.password).toBeTruthy()
  })
  it('rejects an extra-attribute value outside the configured options', () => {
    const enumAttr = [{
      attr: 'destinationIndicator',
      options: [{ value: '' }, { value: 'HideExternally' }, { value: 'HideCompletely' }],
    }]
    const meta = { maxPasswordLength: 72, userAttrs: enumAttr }
    const bad = { uid: 'anna', sn: 'M', extra: { destinationIndicator: 'Whatever' } }
    expect(validateRow(bad, buildContext(meta, [], [], [bad])).errors['extra:destinationIndicator']).toBeTruthy()
    const ok = { uid: 'anna', sn: 'M', extra: { destinationIndicator: 'HideExternally' } }
    expect(validateRow(ok, buildContext(meta, [], [], [ok])).errors['extra:destinationIndicator']).toBeFalsy()
    const empty = { uid: 'anna', sn: 'M', extra: { destinationIndicator: '' } }
    expect(validateRow(empty, buildContext(meta, [], [], [empty])).errors['extra:destinationIndicator']).toBeFalsy()
  })
})

describe('validateRow — allowDuplicateMail (generated test users)', () => {
  const rowAt = (i, mail) => ({ uid: `anna_m00${i}`, sn: 'Müller', givenName: 'Anna', mail, extra: {} })

  it('blocks a mail duplicated within the batch unless allowDuplicateMail is set', () => {
    const fields = [rowAt(0, 'anna.mueller@x.de'), rowAt(1, 'anna.mueller@x.de')]
    const strict = ctxFor(fields)
    expect(validateRow(fields[1], strict, { index: 1 }).errors.mail).toMatch(/doppelt/)

    const relaxed = ctxFor(fields, [], { allowDuplicateMail: true })
    expect(validateRow(fields[1], relaxed, { index: 1 }).errors.mail).toBeFalsy()
  })

  it('blocks a mail already owned by another directory user unless allowDuplicateMail is set', () => {
    const row = rowAt(0, 'anna.mueller@x.de')
    const existing = [{ uid: 'real.person', mail: { mail: 'anna.mueller@x.de' } }]
    const strict = ctxFor([row], existing)
    expect(validateRow(row, strict, { index: 0 }).errors.mail).toMatch(/gehört bereits real\.person/)

    const relaxed = ctxFor([row], existing, { allowDuplicateMail: true })
    expect(validateRow(row, relaxed, { index: 0 }).errors.mail).toBeFalsy()
  })
})

describe('rowsToFields / toRowPayload', () => {
  it('materializes mapped columns including aliases and extra', () => {
    const mapping = ['uid', 'sn', 'aliases', 'extra:st', '']
    const [f] = rowsToFields([['anna', 'Müller', 'a@x.de, b@x.de', 'NI', 'junk']], mapping)
    expect(f).toEqual({ uid: 'anna', sn: 'Müller', aliases: ['a@x.de', 'b@x.de'], extra: { st: 'NI' } })
  })
  it('builds the row payload with posix defaults and configured extras', () => {
    const f = { uid: 'anna', sn: 'Müller', givenName: 'Anna', password: 'pw', extra: { st: 'NI' } }
    const p = toRowPayload(f, 3, { posix: true, primaryGroup: 'users', userAttrs })
    expect(p.row).toBe(3)
    expect(p.cn).toBe('Anna Müller')
    expect(p.posix.primaryGroup).toBe('users')
    expect(p.extra).toEqual({ st: 'NI', ou: '', telephoneNumber: '', funkrufname: '' })
    expect(p.mail).toBeUndefined()
    expect(p.password).toBe('pw')
    expect(p.generatePassword).toBeUndefined()
  })
  it('leaves the credential of a row without a password to the server', () => {
    const f = { uid: 'anna', sn: 'Müller' }
    // Default: no password, no flag -- the server issues an activation link.
    const link = toRowPayload(f, 0, {})
    expect(link.password).toBe('')
    expect(link.generatePassword).toBeUndefined()
    // With the option the server generates a password instead.
    expect(toRowPayload(f, 0, { generatePassword: true }).generatePassword).toBe(true)
    // A row's own password always wins over the option.
    const own = toRowPayload({ ...f, password: 'pw' }, 0, { generatePassword: true })
    expect(own.password).toBe('pw')
    expect(own.generatePassword).toBeUndefined()
  })
})

describe('applyExtraDefaults', () => {
  const attrs = [
    { attr: 'destinationIndicator', default: 'ShowEverywhere', options: [{ value: 'ShowEverywhere' }, { value: 'HideExternally' }] },
    { attr: 'title' },
  ]

  it('preselects the default only where a row has no value', () => {
    const fields = applyExtraDefaults([
      { uid: 'a', extra: {} },
      { uid: 'b', extra: { destinationIndicator: 'HideExternally' } },
      { uid: 'c' },
    ], attrs)
    expect(fields.map((f) => f.extra.destinationIndicator)).toEqual(['ShowEverywhere', 'HideExternally', 'ShowEverywhere'])
    expect(fields[0].extra.title).toBeUndefined()
  })

  it('has the default written for a row left as it is, and a chosen value otherwise', () => {
    const [untouched, changed] = applyExtraDefaults([{ uid: 'a', extra: {} }, { uid: 'b', extra: {} }], attrs)
    changed.extra.destinationIndicator = 'HideExternally'
    expect(toRowPayload(untouched, 0, { userAttrs: attrs }).extra.destinationIndicator).toBe('ShowEverywhere')
    expect(toRowPayload(changed, 1, { userAttrs: attrs }).extra.destinationIndicator).toBe('HideExternally')
  })
})

describe('deriveUid', () => {
  it('builds vorname.nachname with German transliteration', () => {
    expect(deriveUid('Jörn', 'Peinelt')).toBe('joern.peinelt')
    expect(deriveUid('Benjamin', 'Schöbel')).toBe('benjamin.schoebel')
    expect(deriveUid('Änne', 'Straß')).toBe('aenne.strass')
    expect(deriveUid('Jürgen', 'Örtel')).toBe('juergen.oertel')
  })
  it('keeps hyphens, drops spaces and other characters', () => {
    expect(deriveUid('Karl-Heinz', 'Müller')).toBe('karl-heinz.mueller')
    expect(deriveUid('Anna Maria', "D'Angelo-de Vries")).toBe('annamaria.dangelo-devries')
  })
  it('handles missing parts and enforces the uid pattern', () => {
    expect(deriveUid('', 'Müller')).toBe('mueller')
    expect(deriveUid('Anna', '')).toBe('anna')
    expect(deriveUid('', '')).toBe('')
    expect(deriveUid('123', '456')).toBe('')
    const long = deriveUid('Maximiliane-Alexandra', 'Müller-Lüdenscheidt-Wackersberg')
    expect(long.length).toBeLessThanOrEqual(32)
    expect(long).toMatch(UID_PATTERN)
  })
})

describe('resolveUids', () => {
  const row = (givenName, sn, mail = '', uid = '') => ({ uid, givenName, sn, mail, extra: {} })

  it('suffixes duplicates within the file', () => {
    const fields = [row('Anna', 'Müller'), row('Anna', 'Müller'), row('Anna', 'Müller')]
    const res = resolveUids(fields, [])
    expect(fields.map((f) => f.uid)).toEqual(['anna.mueller', 'anna.mueller2', 'anna.mueller3'])
    expect(fields[0].uidSuffixed).toBeUndefined()
    expect(fields[1].uidSuffixed).toBe(true)
    expect(res).toEqual({ derived: 3, suffixed: 2 })
  })

  it('keeps the collision when the existing user has the same mail (case-insensitive, incl. alias)', () => {
    const existing = [
      { uid: 'anna.mueller', mail: { mail: 'Anna.Mueller@x.de', aliases: ['am@x.de'] } },
    ]
    const same = [row('Anna', 'Müller', 'anna.mueller@X.DE')]
    resolveUids(same, existing)
    expect(same[0].uid).toBe('anna.mueller') // stays colliding -> import skips as "exists"
    expect(same[0].uidSuffixed).toBeUndefined()

    const viaAlias = [row('Anna', 'Müller', 'AM@x.de')]
    resolveUids(viaAlias, existing)
    expect(viaAlias[0].uid).toBe('anna.mueller')
  })

  it('suffixes when the existing user has a different or no mail', () => {
    const existing = [{ uid: 'anna.mueller', mail: { mail: 'other@x.de' } }, { uid: 'anna.mueller2' }]
    const fields = [row('Anna', 'Müller', 'anna2@x.de'), row('Anna', 'Müller')]
    const res = resolveUids(fields, existing)
    // anna.mueller and anna.mueller2 are taken -> 3, then 4.
    expect(fields.map((f) => f.uid)).toEqual(['anna.mueller3', 'anna.mueller4'])
    expect(res.suffixed).toBe(2)
  })

  it('never rewrites explicit usernames and avoids them when suffixing', () => {
    const fields = [row('Anna', 'Müller', '', 'anna.mueller2'), row('Anna', 'Müller')]
    resolveUids(fields, [{ uid: 'anna.mueller' }])
    expect(fields[0].uid).toBe('anna.mueller2')
    expect(fields[1].uid).toBe('anna.mueller3')
  })

  it('does not suffix the same person appearing twice in the file (same mail)', () => {
    const fields = [row('Anna', 'Müller', 'anna@x.de'), row('Anna', 'Müller', 'ANNA@x.de')]
    const res = resolveUids(fields, [])
    expect(fields.map((f) => f.uid)).toEqual(['anna.mueller', 'anna.mueller'])
    expect(fields[1].uidSuffixed).toBeUndefined()
    expect(res.suffixed).toBe(0)

    // Validation then reports the duplicate at the MAIL of the later row only;
    // the derived uid is just a symptom and stays unflagged.
    const ctx = ctxFor(fields)
    const first = validateRow(fields[0], ctx, { index: 0 })
    const second = validateRow(fields[1], ctx, { index: 1 })
    expect(first).toEqual({ level: 'ok', errors: {} })
    expect(second.level).toBe('invalid')
    expect(second.errors.uid).toBeUndefined()
    expect(second.errors.mail).toMatch(/doppelt/)
  })

  it('reports both rows as "exists" when the same directory user is uploaded twice', () => {
    const existing = [{ uid: 'anna.mueller', mail: { mail: 'anna@x.de' } }]
    const fields = [row('Anna', 'Müller', 'anna@x.de'), row('Anna', 'Müller', 'anna@x.de')]
    resolveUids(fields, existing)
    expect(fields.map((f) => f.uid)).toEqual(['anna.mueller', 'anna.mueller'])
    const ctx = ctxFor(fields, existing)
    expect(validateRow(fields[0], ctx, { index: 0 }).level).toBe('conflict')
    expect(validateRow(fields[1], ctx, { index: 1 }).level).toBe('conflict')
  })

  it('re-resolving after a corrected mail turns a suffixed row back into the collision (same person)', () => {
    const existing = [{ uid: 'anna.mueller', mail: { mail: 'anna.mueller@x.de' } }]
    const fields = [row('Anna', 'Müller', 'tippfehler@x.de')]
    resolveUids(fields, existing)
    expect(fields[0].uid).toBe('anna.mueller2')
    expect(fields[0].uidBase).toBe('anna.mueller')

    // The admin fixes the wrong mail; the wizard clears the derived uid and
    // re-runs the decision (this is what ImportUsers.reresolve does).
    fields[0].mail = 'anna.mueller@x.de'
    fields[0].uid = ''
    delete fields[0].uidSuffixed
    const res = resolveUids(fields, existing)
    expect(fields[0].uid).toBe('anna.mueller') // back to "same person" -> exists/skip
    expect(fields[0].uidSuffixed).toBeUndefined()
    expect(res.suffixed).toBe(0)
  })

  it('keeps suffixed uids within 32 chars and the uid pattern', () => {
    const fields = [
      row('Maximiliane-Alexandra', 'Müller-Lüdenscheidt-Wackersberg'),
      row('Maximiliane-Alexandra', 'Müller-Lüdenscheidt-Wackersberg'),
    ]
    resolveUids(fields, [])
    for (const f of fields) {
      expect(f.uid.length).toBeLessThanOrEqual(32)
      expect(f.uid).toMatch(UID_PATTERN)
    }
    expect(fields[1].uid.endsWith('2')).toBe(true)
  })
})

describe('lookupKeys', () => {
  it('asks for what the rows could collide with, each value once', () => {
    const keys = lookupKeys([
      { uid: 'anna', mail: 'Anna@Example.org', uidNumber: '10001' },
      { uid: 'anna', mail: 'anna@example.org' },
      { uid: 'bert', uidNumber: 'abc' },
      { uid: 'carla', uidNumber: '-3' },
    ])
    expect(keys).toEqual({
      uids: ['anna', 'bert', 'carla'], uidPrefixes: [], mails: ['anna@example.org'], uidNumbers: [10001],
    })
  })
  it('asks for a prefix where the uid is derived from the name', () => {
    // Namesakes get "anna.mueller2", "anna.mueller3" ...: which are free is
    // only known with every uid that starts like the name.
    const keys = lookupKeys([{ givenName: 'Anna', sn: 'Müller', mail: 'a@b.de' }])
    expect(keys).toEqual({ uids: [], uidPrefixes: ['anna.mueller'], mails: ['a@b.de'], uidNumbers: [] })
  })
  it('keeps asking by prefix once a derived uid is assigned', () => {
    const f = { givenName: 'Anna', sn: 'Müller' }
    resolveUids([f], [{ uid: 'anna.mueller' }])
    expect(f.uid).toBe('anna.mueller2')
    expect(lookupKeys([f])).toMatchObject({ uids: [], uidPrefixes: ['anna.mueller'] })
    // A uid the admin typed is asked for as it is.
    expect(lookupKeys([{ ...f, uid: 'amueller', uidManual: true }])).toMatchObject({ uids: ['amueller'], uidPrefixes: [] })
  })
  it('asks for nothing where no uid can be derived', () => {
    expect(lookupKeys([{ givenName: '', sn: '' }, {}])).toEqual({ uids: [], uidPrefixes: [], mails: [], uidNumbers: [] })
  })
  it('finds every suffixed namesake through the prefix', () => {
    // resolveUids judged with the prefix matches alone decides as it would
    // with the whole directory.
    const directory = [
      { uid: 'anna.mueller' }, { uid: 'anna.mueller2' }, { uid: 'anna.mueller3' },
      { uid: 'bert.meier' }, { uid: 'zoe' },
    ]
    const rows = () => [{ givenName: 'Anna', sn: 'Müller' }, { givenName: 'Bert', sn: 'Meier' }]
    const whole = rows()
    resolveUids(whole, directory)
    const { uidPrefixes } = lookupKeys(rows())
    const matches = directory.filter((u) => uidPrefixes.some((p) => u.uid.startsWith(p)))
    expect(matches.map((u) => u.uid)).not.toContain('zoe')
    const targeted = rows()
    resolveUids(targeted, matches)
    expect(targeted.map((f) => f.uid)).toEqual(whole.map((f) => f.uid))
    expect(targeted.map((f) => f.uid)).toEqual(['anna.mueller4', 'bert.meier2'])
  })
})

describe('uidLookupPrefix', () => {
  it('is what every suffixed form of a long uid starts with', () => {
    const base = deriveUid('Maximilian-Alexander', 'Freiherr-von-Hohenstein')
    expect(base.length).toBe(32)
    const prefix = uidLookupPrefix(base)
    const f = { givenName: 'Maximilian-Alexander', sn: 'Freiherr-von-Hohenstein' }
    const taken = [{ uid: base }]
    for (let n = 2; n < 1200; n++) {
      const g = { ...f }
      resolveUids([g], taken)
      expect(g.uid.startsWith(prefix)).toBe(true)
      taken.push({ uid: g.uid })
      if (n > 12 && n < 990) n += 97 // sample the two-, three- and four-digit suffixes
    }
    expect(base.startsWith(prefix)).toBe(true)
  })
  it('leaves a short uid as it is', () => {
    expect(uidLookupPrefix('anna.mueller')).toBe('anna.mueller')
  })
})

describe('lookupKeys for a batch that may share addresses', () => {
  it('does not ask about the addresses', () => {
    const rows = [{ uid: 'erika_b000', mail: 'erika@example.org' }, { uid: 'erika_b001', mail: 'erika@example.org' }]
    expect(lookupKeys(rows, { mails: false })).toEqual({ uids: ['erika_b000', 'erika_b001'], uidPrefixes: [], mails: [], uidNumbers: [] })
    expect(lookupKeys(rows).mails).toEqual(['erika@example.org'])
  })
})
