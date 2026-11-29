import { describe, expect, it } from 'vitest'
import { activationLink, formatExpiry, isActivationPath, isCompleteToken, parseActivationFragment } from './activation.js'

const token = '1758536400.Kx7QmZ4tAAAAAAAAAAAAAAAAAAAAAAAA'

describe('activationLink', () => {
  it('puts uid and token into the fragment, not the path or query', () => {
    const link = activationLink('https://weft.example.org', 'alice', token)
    const url = new URL(link)
    expect(url.origin).toBe('https://weft.example.org')
    expect(url.pathname).toBe('/activate')
    expect(url.search).toBe('')
    expect(url.hash).toContain('alice')
    expect(url.hash).toContain(token)
  })

  it('round-trips through parseActivationFragment', () => {
    for (const uid of ['alice', 'j.doe', 'a_b-c.1']) {
      const url = new URL(activationLink('http://localhost:8080', uid, token))
      expect(parseActivationFragment(url.hash)).toEqual({ uid, token })
    }
  })
})

describe('parseActivationFragment', () => {
  it('returns empty strings for whatever is missing', () => {
    expect(parseActivationFragment('')).toEqual({ uid: '', token: '' })
    expect(parseActivationFragment(undefined)).toEqual({ uid: '', token: '' })
    expect(parseActivationFragment('#uid=alice')).toEqual({ uid: 'alice', token: '' })
    expect(parseActivationFragment('#nonsense')).toEqual({ uid: '', token: '' })
  })
})

describe('isCompleteToken', () => {
  it('accepts a full token', () => {
    expect(isCompleteToken(token)).toBe(true)
  })

  it('rejects a token that lost or gained characters', () => {
    expect(isCompleteToken('')).toBe(false)
    expect(isCompleteToken(undefined)).toBe(false)
    expect(isCompleteToken(token.slice(0, -1))).toBe(false) // cut off when copied
    expect(isCompleteToken(token.slice(0, 20))).toBe(false)
    expect(isCompleteToken('1758536400')).toBe(false) // cut at the dot
    expect(isCompleteToken(`${token}.`)).toBe(false) // sentence punctuation swept up
    expect(isCompleteToken(`${token.slice(0, -1)}_`)).toBe(false) // not in the alphabet
    expect(isCompleteToken(`${token.slice(0, 20)} ${token.slice(20)}`)).toBe(false) // line wrap
  })
})

describe('isActivationPath', () => {
  it('matches the activation page only', () => {
    expect(isActivationPath('/activate')).toBe(true)
    expect(isActivationPath('/activate/')).toBe(true)
    expect(isActivationPath('/')).toBe(false)
    expect(isActivationPath('/activate/x')).toBe(false)
    expect(isActivationPath('/api/activate')).toBe(false)
  })
})

describe('formatExpiry', () => {
  it('formats a server timestamp and survives garbage', () => {
    expect(formatExpiry('2026-12-06T10:00:00Z', 'de')).toMatch(/2026/)
    expect(formatExpiry('2026-12-06T10:00:00Z', 'en')).toMatch(/2026/)
    expect(formatExpiry('not a date', 'de')).toBe('')
  })
})
