// Helpers for acting on many users at once from the browser. There is no bulk
// endpoint behind them: each user goes through the same request a single
// click would send, one after the other, so the server needs no second code
// path and every user gets its own answer.

const PAGE_SIZE = 200 // the largest page GET /users hands out

// fetchAllUsers pages through GET /users until every match is collected.
// query is a URL query string without the paging parameters ("pending=expired").
export async function fetchAllUsers(get, query = '') {
  const out = []
  for (let page = 1; ; page++) {
    const params = new URLSearchParams(query)
    params.set('page', String(page))
    params.set('pageSize', String(PAGE_SIZE))
    const resp = await get('/users?' + params)
    out.push(...resp.users)
    if (resp.users.length === 0 || out.length >= resp.total) return out
  }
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
