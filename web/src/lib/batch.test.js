import { describe, expect, it } from 'vitest'
import { fetchAllUsers, runEach } from './batch.js'

describe('fetchAllUsers', () => {
  it('collects every page and keeps the query', async () => {
    const all = Array.from({ length: 450 }, (_, i) => ({ uid: 'u' + i }))
    const calls = []
    const get = async (path) => {
      calls.push(path)
      const q = new URLSearchParams(path.split('?')[1])
      const page = Number(q.get('page'))
      const size = Number(q.get('pageSize'))
      return { users: all.slice((page - 1) * size, page * size), total: all.length }
    }
    const got = await fetchAllUsers(get, 'pending=expired')
    expect(got).toHaveLength(450)
    expect(calls).toHaveLength(3)
    expect(calls.every((c) => c.includes('pending=expired'))).toBe(true)
  })
  it('stops on an empty result', async () => {
    expect(await fetchAllUsers(async () => ({ users: [], total: 0 }))).toEqual([])
  })
  it('stops when the list shrinks while paging', async () => {
    // total says 400, but the second page comes back empty
    const get = async (path) =>
      path.includes('page=1&') ? { users: Array(200).fill({}), total: 400 } : { users: [], total: 200 }
    expect(await fetchAllUsers(get)).toHaveLength(200)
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
