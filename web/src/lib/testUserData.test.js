import { describe, expect, it } from 'vitest'
import { UID_PATTERN } from './importModel.js'
import {
  generateTestUsers, nextTestUserNumber, testUserExtra, testUserMail, testUserMailDomain, testUserUid,
} from './testUserData.js'

describe('generateTestUsers', () => {
  it('names rows givenname_s### with zero-padded, sequential numbers', () => {
    const rows = generateTestUsers({ givenName: 'Anna', sn: 'Müller', start: 0, count: 3 })
    expect(rows.map((r) => r.uid)).toEqual(['anna_m000', 'anna_m001', 'anna_m002'])
    for (const r of rows) expect(r.uid).toMatch(UID_PATTERN)
  })

  it('respects a non-zero start and transliterates umlauts', () => {
    const rows = generateTestUsers({ givenName: 'Jürgen', sn: 'Örtel', start: 7, count: 2 })
    expect(rows.map((r) => r.uid)).toEqual(['juergen_o007', 'juergen_o008'])
  })

  it('carries givenName/sn through for the review table and validation', () => {
    const [row] = generateTestUsers({ givenName: 'Anna', sn: 'Müller', count: 1 })
    expect(row.givenName).toBe('Anna')
    expect(row.sn).toBe('Müller')
    expect(row.cn).toBe('')
  })

  it('only fills extra attributes that are actually configured', () => {
    const userAttrs = [{ attr: 'st' }, { attr: 'telephoneNumber' }]
    const [row] = generateTestUsers({ givenName: 'Anna', sn: 'Müller', count: 1, userAttrs })
    expect(Object.keys(row.extra).sort()).toEqual(['st', 'telephoneNumber'])
    expect(row.extra.st).toBeTruthy()
    expect(row.extra.telephoneNumber).toMatch(/^\+49 \d+ \d{4}$/)
  })

  it('fills no extra attributes when none are configured', () => {
    const [row] = generateTestUsers({ givenName: 'Anna', sn: 'Müller', count: 1 })
    expect(row.extra).toEqual({})
  })

  it('sets mail only when a domain is given', () => {
    const [withDomain] = generateTestUsers({ givenName: 'Anna', sn: 'Müller', count: 1, mailDomain: 'beispiel.de' })
    expect(withDomain.mail).toBe('anna.mueller@beispiel.de')
    const [withoutDomain] = generateTestUsers({ givenName: 'Anna', sn: 'Müller', count: 1 })
    expect(withoutDomain.mail).toBe('')
  })

  it('generates the requested count with no duplicate uids', () => {
    const rows = generateTestUsers({ givenName: 'Bob', sn: 'Smith', count: 50 })
    expect(rows).toHaveLength(50)
    expect(new Set(rows.map((r) => r.uid)).size).toBe(50)
  })

  it('leaves password blank by default, so each row gets its own password later', () => {
    const rows = generateTestUsers({ givenName: 'Anna', sn: 'Müller', count: 3 })
    expect(rows.every((r) => r.password === '')).toBe(true)
  })

  it('applies a uniform password to every row when given', () => {
    const rows = generateTestUsers({ givenName: 'Anna', sn: 'Müller', count: 3, password: 'einheitlich-123' })
    expect(rows.every((r) => r.password === 'einheitlich-123')).toBe(true)
  })
})

describe('testUserUid / nextTestUserNumber', () => {
  it('names a single test user like the block generator does', () => {
    expect(testUserUid('Jürgen', 'Örtel', 7)).toBe('juergen_o007')
    expect(testUserUid('Anna', 'Müller')).toBe('anna_m000')
    expect(testUserUid('Anna', 'Müller', 1234)).toBe('anna_m1234')
  })

  it('continues after the highest number taken for that name', () => {
    expect(nextTestUserNumber('Anna', 'Müller', [])).toBe(0)
    expect(nextTestUserNumber('Anna', 'Müller', ['anna_m000', 'anna_m004', 'bob_s009'])).toBe(5)
  })

  it('ignores uids that only look similar', () => {
    const uids = ['anna_m', 'anna_m12', 'anna_m00x', 'anna_maier', 'hanna_m050', 'anna_n020']
    expect(nextTestUserNumber('Anna', 'Müller', uids)).toBe(0)
  })
})

describe('testUserExtra', () => {
  it('fills the configured attributes it knows and no others', () => {
    const extra = testUserExtra([{ attr: 'l' }, { attr: 'labeledURI' }])
    expect(Object.keys(extra)).toEqual(['l'])
    expect(extra.l).toBeTruthy()
  })

  it('picks one of the configured options where an attribute has them', () => {
    const options = [{ value: 'a' }, { value: 'b' }]
    for (let i = 0; i < 20; i++) {
      expect(['a', 'b']).toContain(testUserExtra([{ attr: 'title', options }]).title)
    }
  })
})

describe('test user mail', () => {
  it('builds the test domain of a state under the parent domain', () => {
    expect(testUserMailDomain('Bayern', 'example.org')).toBe('bayern.example.org')
    expect(testUserMailDomain('Baden-Württemberg', 'example.org')).toBe('baden-wuerttemberg.example.org')
    expect(testUserMailDomain('Thüringen', 'example.org')).toBe('thueringen.example.org')
  })

  it('picks a state when there is none to go by', () => {
    for (const st of ['', undefined, ' - ']) {
      expect(testUserMailDomain(st, 'example.org')).toMatch(/^[a-z]+(-[a-z]+)?\.example\.org$/)
    }
  })

  it('addresses a test user in a domain', () => {
    expect(testUserMail('Jürgen', 'Örtel', 'bayern.example.org')).toBe('juergen.oertel@bayern.example.org')
  })

  it('gives each generated row an address in the test domain of its state', () => {
    const rows = generateTestUsers({
      givenName: 'Anna', sn: 'Müller', count: 30, mailParentDomain: 'example.org', userAttrs: [{ attr: 'st' }],
    })
    for (const r of rows) {
      expect(r.mail).toBe(`anna.mueller@${testUserMailDomain(r.extra.st, 'example.org')}`)
    }
    expect(new Set(rows.map((r) => r.mail)).size).toBeGreaterThan(1)
  })

  it('uses a test domain even when st is not a configured attribute', () => {
    const [row] = generateTestUsers({ givenName: 'Anna', sn: 'Müller', count: 1, mailParentDomain: 'example.org' })
    expect(row.extra).toEqual({})
    expect(row.mail).toMatch(/^anna\.mueller@[a-z-]+\.example\.org$/)
  })

  it('lets an explicit mail domain win over the test domains', () => {
    const [row] = generateTestUsers({
      givenName: 'Anna', sn: 'Müller', count: 1, mailDomain: 'beispiel.de', mailParentDomain: 'example.org',
    })
    expect(row.mail).toBe('anna.mueller@beispiel.de')
  })
})
