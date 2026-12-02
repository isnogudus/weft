// Helpers for acting on many users at once from the browser. There is no bulk
// endpoint behind them: each user goes through the same request a single
// click would send, one after the other, so the server needs no second code
// path and every user gets its own answer.

// fetchAllUsers collects every user GET /users matches, in one request
// (all=1). Paging through the list instead would be slow for no gain: the
// server binds to the directory and reads all users for every page it is
// asked for, so ten pages cost ten times one. query is a URL query string
// without paging parameters ("pending=expired", "q=anna").
export async function fetchAllUsers(get, query = '') {
  const params = new URLSearchParams(query)
  params.set('all', '1')
  const resp = await get('/users?' + params)
  return resp.users || []
}

const LOOKUP_KINDS = ['uids', 'uidPrefixes', 'mails', 'uidNumbers']
const LOOKUP_CHUNK = 500 // keys per request; the server takes up to 2000

// lookupUsers asks the directory which users hold one of the given uids, uid
// prefixes, mail addresses or uidNumbers (POST /users/lookup) and returns
// them, each once. The server searches for exactly these values, so the cost
// follows the size of the question, not the size of the directory. A large
// question goes out in several requests.
export async function lookupUsers(post, keys) {
  const flat = []
  for (const kind of LOOKUP_KINDS) for (const v of keys[kind] || []) flat.push([kind, v])
  const byUid = new Map()
  for (let i = 0; i < flat.length; i += LOOKUP_CHUNK) {
    const body = { uids: [], uidPrefixes: [], mails: [], uidNumbers: [] }
    for (const [kind, v] of flat.slice(i, i + LOOKUP_CHUNK)) body[kind].push(v)
    const resp = await post('/users/lookup', body)
    for (const u of resp.users || []) byUid.set(u.uid, u)
  }
  return [...byUid.values()]
}

// runEach calls fn for every item in turn and sorts the outcomes: ok holds
// { item, result }, failed { item, error }. One failure does not stop the
// rest -- except a lost session (401), after which every further request
// would fail the same way; the items not reached are returned as skipped.
export async function runEach(items, fn, onProgress) {
  const ok = []
  const failed = []
  let i = 0
  for (; i < items.length; i++) {
    const item = items[i]
    try {
      ok.push({ item, result: await fn(item) })
    } catch (err) {
      failed.push({ item, error: (err && err.message) || String(err) })
      if (err && err.status === 401) { i++; break }
    }
    onProgress?.(i + 1)
  }
  return { ok, failed, skipped: items.slice(i) }
}
