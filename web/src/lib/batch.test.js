import { describe, expect, it } from 'vitest'
import { fetchAllUsers, lookupUsers, runEach } from './batch.js'

describe('fetchAllUsers', () => {
  it('asks once for everything and keeps the query', async () => {
    const all = Array.from({ length: 450 }, (_, i) => ({ uid: 'u' + i }))
    const calls = []
    const get = async (path) => {
      calls.push(path)
      return { users: all, total: all.length }
    }
    const got = await fetchAllUsers(get, 'pending=expired')
    expect(got).toHaveLength(450)
    expect(calls).toHaveLength(1)
    const q = new URLSearchParams(calls[0].split('?')[1])
    expect(q.get('all')).toBe('1')
    expect(q.get('pending')).toBe('expired')
    expect(q.has('page')).toBe(false)
  })
  it('returns an empty list for no match', async () => {
    expect(await fetchAllUsers(async () => ({ users: [], total: 0 }))).toEqual([])
    expect(await fetchAllUsers(async () => ({ total: 0 }))).toEqual([])
  })
})

describe('lookupUsers', () => {
  it('posts the keys and returns each user once', async () => {
    const calls = []
    const post = async (path, body) => {
      calls.push([path, body])
      return { users: [{ uid: 'anna' }, { uid: 'bert' }] }
    }
    const got = await lookupUsers(post, { uids: ['anna'], mails: ['b@example.org'] })
    expect(calls).toEqual([['/users/lookup', { uids: ['anna'], uidPrefixes: [], mails: ['b@example.org'], uidNumbers: [] }]])
    expect(got.map((u) => u.uid)).toEqual(['anna', 'bert'])
  })
  it('splits a large question and merges the answers', async () => {
    const uids = Array.from({ length: 1100 }, (_, i) => 'u' + i)
    const sizes = []
    const post = async (_path, body) => {
      const n = body.uids.length + body.uidPrefixes.length + body.mails.length + body.uidNumbers.length
      sizes.push(n)
      // u0 is reported by every request; it must come back once
      return { users: [{ uid: 'u0' }, ...body.mails.map((m) => ({ uid: 'owner-of-' + m }))] }
    }
    const got = await lookupUsers(post, { uids, mails: ['x@example.org'] })
    expect(sizes).toEqual([500, 500, 101])
    expect(got.map((u) => u.uid).sort()).toEqual(['owner-of-x@example.org', 'u0'])
  })
  it('asks nothing for no keys', async () => {
    let asked = 0
    expect(await lookupUsers(async () => { asked++; return { users: [] } }, {})).toEqual([])
    expect(asked).toBe(0)
  })
})

describe('runEach', () => {
  it('keeps going after a failure and reports each outcome', async () => {
    const progress = []
    const res = await runEach(['a', 'b', 'c'], async (x) => {
      if (x === 'b') throw new Error('nope')
      return x.toUpperCase()
    }, (n) => progress.push(n))
    expect(res.ok).toEqual([{ item: 'a', result: 'A' }, { item: 'c', result: 'C' }])
    expect(res.failed).toEqual([{ item: 'b', error: 'nope' }])
    expect(res.skipped).toEqual([])
    expect(progress).toEqual([1, 2, 3])
  })
  it('stops when the session is lost', async () => {
    const seen = []
    const res = await runEach(['a', 'b', 'c'], async (x) => {
      seen.push(x)
      if (x === 'b') throw Object.assign(new Error('session expired'), { status: 401 })
    })
    expect(seen).toEqual(['a', 'b'])
    expect(res.ok).toHaveLength(1)
    expect(res.failed).toEqual([{ item: 'b', error: 'session expired' }])
    expect(res.skipped).toEqual(['c'])
  })
})
