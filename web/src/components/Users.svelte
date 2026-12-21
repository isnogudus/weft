<script>
  import { api } from '../lib/api.js'
  import { app } from '../lib/store.svelte.js'
  import { i18n, t } from '../lib/i18n.svelte.js'
  import { formatExpiry } from '../lib/activation.js'
  import UserEditor from './UserEditor.svelte'
  import UserDetail from './UserDetail.svelte'
  import RenameUser from './RenameUser.svelte'
  import ResetPassword from './ResetPassword.svelte'
  import UserGroups from './UserGroups.svelte'
  import ImportUsers from './ImportUsers.svelte'
  import ExpiredAccounts from './ExpiredAccounts.svelte'

  let users = $state([])
  let term = $state('')
  let loading = $state(true)
  let error = $state('')

  let page = $state(1)
  let pageSize = $state(25)
  let total = $state(0)
  const totalPages = $derived(Math.max(1, Math.ceil(total / pageSize)))
  // Unfiltered count of every user in the directory, independent of the
  // search term (which narrows `total` above to just the matches).
  let grandTotal = $state(0)

  // With activation marker attribute set, the directory notes which users have an
  // activation link outstanding; the list marks them and can show only them.
  const markerEnabled = !!app.meta?.activationMarker
  // Links are issued but not recorded: the list cannot say who has one open,
  // and says that instead of looking as if nobody had.
  const markerMissing = !!app.meta?.activationEnabled && !markerEnabled
  // Which accounts the list shows: 'all', 'pending' (link outstanding,
  // expired ones included), 'expired' or 'locked'.
  let filter = $state('all')
  let pendingTotal = $state(0)
  // Links that ran out unredeemed leave accounts nobody can log in to; the
  // admin deals with them in one dialog (ExpiredAccounts).
  let expiredTotal = $state(0)
  let cleaningUp = $state(false)
  // Locked accounts keep their password but cannot log in.
  let lockedTotal = $state(0)
  // Under the two activation filters the list says until when each link is
  // (or was) good.
  const showExpiry = $derived(filter === 'pending' || filter === 'expired')

  let editing = $state(null)   // user object or {} for new
  let detail = $state(null)    // user object (read-only view)
  let renaming = $state(null)  // user object
  let resetting = $state(null) // user object
  let viewing = $state(null)   // uid (groups modal)
  let importing = $state(false)
  // uid and cn hold the identical value when the directory names entries by
  // cn (see UserEditor.svelte) -- showing both columns would just repeat it.
  const idAttrIsCN = app.meta?.userIdAttr === 'cn'

  async function load() {
    loading = true
    error = ''
    try {
      const params = new URLSearchParams({ page: String(page), pageSize: String(pageSize) })
      if (term) params.set('q', term)
      if (filter === 'pending') params.set('pending', '1')
      if (filter === 'expired') params.set('pending', 'expired')
      if (filter === 'locked') params.set('locked', '1')
      const resp = await api.get('/users?' + params)
      users = resp.users
      total = resp.total
      // The requested page can end up past the last one (e.g. after a delete
      // shrinks the result set) -- step back rather than show a blank table.
      if (users.length === 0 && page > 1 && total > 0) {
        page = Math.max(1, Math.ceil(total / pageSize))
        return load()
      }
    } catch (e) {
      error = e.message
    } finally {
      loading = false
    }
  }

  function search() { page = 1; load() }
  function setFilter(f) { filter = f; page = 1; load() }
  function goToPage(n) { page = Math.min(Math.max(1, n), totalPages); load() }
  function changePageSize(n) { pageSize = n; page = 1; load() }

  // Independent of the (possibly search-filtered) paginated list; refreshed
  // whenever the user count could have changed.
  async function loadGrandTotal() {
    try {
      const resp = await api.get('/users?pageSize=1')
      grandTotal = resp.total
      pendingTotal = resp.counts?.pending ?? 0
      expiredTotal = resp.counts?.expired ?? 0
      lockedTotal = resp.counts?.locked ?? 0
    } catch { /* shown totals just stay stale; the main list surfaces errors */ }
  }

  // A password set, a link issued or a lock changes the counts above the list.
  function reload() { load(); loadGrandTotal() }

  async function remove(u) {
    if (!confirm(t('Benutzer "{uid}" wirklich löschen?', { uid: u.uid }))) return
    try { await api.del('/users/' + u.uid); await load(); await loadGrandTotal() }
    catch (e) { error = e.message }
  }

  function onSaved() { editing = null; reload() }

  $effect(() => { reload() })
</script>

<p class="muted" style="margin:0 0 0.5rem">
  {t('Insgesamt {n} Benutzer', { n: grandTotal })}{#if markerMissing}. {t('Offene Aktivierungslinks werden nicht angezeigt, weil in weft.conf „marker attribute“ nicht gesetzt ist.')}{/if}
</p>
<div class="spread" style="margin-bottom:0.6rem">
  <div class="row">
    <input placeholder={t('Suche (uid, Name) …')} bind:value={term} onkeydown={(e) => e.key === 'Enter' && search()} style="max-width:280px" />
  </div>
  <div class="row">
    {#if markerEnabled && expiredTotal > 0}
      <button onclick={() => (cleaningUp = true)} title={t('Neue Links ausstellen oder die Konten löschen')}>{t('Abgelaufene Links bearbeiten …')}</button>
    {/if}
    <button onclick={() => (importing = true)}>{t('Importieren')}</button>
    <button class="primary" onclick={() => (editing = {})}>{t('Neuer Benutzer')}</button>
  </div>
</div>
<!-- Which accounts to show. The numbers count the whole directory, whatever
     is typed into the search field. -->
<div class="row filters">
  <span class="muted">{t('Anzeigen:')}</span>
  <button class:active={filter === 'all'} onclick={() => setFilter('all')}>{t('Alle')}</button>
  {#if markerEnabled}
    <button class:active={filter === 'pending'} onclick={() => setFilter('pending')}>{t('Nicht aktiviert ({n})', { n: pendingTotal })}</button>
    <button class:active={filter === 'expired'} onclick={() => setFilter('expired')}>{t('Link abgelaufen ({n})', { n: expiredTotal })}</button>
  {/if}
  <button class:active={filter === 'locked'} onclick={() => setFilter('locked')}>{t('Gesperrt ({n})', { n: lockedTotal })}</button>
  <!-- Fetches list and counts anew and keeps search, filter and page -- a
       reload of the browser page would drop all three. -->
  <button class="refresh" onclick={reload} disabled={loading}>{t('Aktualisieren')}</button>
</div>

{#if error}<p class="error">{error}</p>{/if}

<div class="panel">
  {#if loading}
    <p class="muted">{t('Lädt …')}</p>
  {:else if users.length === 0}
    <p class="muted">
      {filter === 'locked' ? t('Keine gesperrten Benutzer.')
        : filter === 'pending' ? t('Alle Benutzer sind aktiviert.')
        : filter === 'expired' ? t('Keine abgelaufenen Links.')
        : t('Keine Benutzer.')}
    </p>
  {:else}
    <table>
      <thead>
        <tr><th>{idAttrIsCN ? 'cn' : 'uid'}</th>{#if !idAttrIsCN}<th>{t('Name')}</th>{/if}<th>POSIX</th><th>{t('Mail')}</th>{#if showExpiry}<th>{t('Link gültig bis')}</th>{/if}<th></th></tr>
      </thead>
      <tbody>
        {#each users as u (u.uid)}
          <tr class="clickable" onclick={() => (detail = u)} title={t('Details anzeigen')}>
            <td>
              <strong>{u.uid}</strong>
              {#if u.locked}
                <span class="tag expired" title={t('Anmelden ist nicht möglich, das Passwort bleibt erhalten.')}>{t('Gesperrt')}</span>
              {/if}
              {#if u.pendingActivation}
                <span class="tag" class:expired={u.pendingActivation.expired}
                  title={t(u.pendingActivation.expired ? 'Link abgelaufen am {date}' : 'Link gültig bis {date}', { date: formatExpiry(u.pendingActivation.expires, i18n.lang) })}>
                  {u.pendingActivation.expired ? t('Link abgelaufen') : t('Nicht aktiviert')}
                </span>
              {/if}
            </td>
            {#if !idAttrIsCN}<td>{u.cn}</td>{/if}
            <td>{u.posix ? `${u.posix.uidNumber}/${u.posix.gidNumber}` : '—'}</td>
            <td>
              {#if u.mail}
                {u.mail.mail || '—'}{#if u.mail.aliases?.length}<div class="muted">{u.mail.aliases.join(', ')}</div>{/if}
              {:else}—{/if}
            </td>
            {#if showExpiry}
              <td class:overdue={u.pendingActivation?.expired} style="white-space:nowrap">
                {u.pendingActivation ? formatExpiry(u.pendingActivation.expires, i18n.lang) : '—'}
              </td>
            {/if}
            <td style="text-align:right; white-space:nowrap" onclick={(e) => e.stopPropagation()}>
              <button onclick={() => (viewing = u.uid)}>{t('Gruppen')}</button>
              <button onclick={() => (resetting = u)}>{t('Passwort')}</button>
              <button onclick={() => (editing = u)}>{t('Bearbeiten')}</button>
              <button class="danger" onclick={() => remove(u)}>{t('Löschen')}</button>
            </td>
          </tr>
        {/each}
      </tbody>
    </table>
    <div class="spread" style="margin-top:0.8rem">
      <span class="muted">{t('{total} Benutzer, Seite {page} von {totalPages}', { total, page, totalPages })}</span>
      <div class="row">
        <label style="margin:0" class="row">
          <span class="muted" style="margin:0">{t('pro Seite')}</span>
          <select value={pageSize} onchange={(e) => changePageSize(Number(e.target.value))}>
            {#each [25, 50, 100] as n (n)}<option value={n}>{n}</option>{/each}
          </select>
        </label>
        <button onclick={() => goToPage(1)} disabled={page <= 1}>«</button>
        <button onclick={() => goToPage(page - 1)} disabled={page <= 1}>{t('Zurück')}</button>
        <button onclick={() => goToPage(page + 1)} disabled={page >= totalPages}>{t('Weiter')}</button>
        <button onclick={() => goToPage(totalPages)} disabled={page >= totalPages}>»</button>
      </div>
    </div>
  {/if}
</div>

{#if detail}
  <UserDetail
    user={detail}
    onClose={() => (detail = null)}
    onChanged={reload}
    onEdit={(u) => { detail = null; editing = u }}
    onRename={(u) => { detail = null; renaming = u }} />
{/if}
{#if renaming}
  <RenameUser user={renaming} onClose={() => (renaming = null)} onDone={() => { renaming = null; reload() }} />
{/if}
{#if editing}
  <UserEditor user={editing} onClose={() => (editing = null)} onSaved={onSaved} />
{/if}
{#if resetting}
  <ResetPassword uid={resetting.uid} locked={resetting.locked} onClose={() => { const changed = markerEnabled || resetting.locked; resetting = null; if (changed) reload() }} />
{/if}
{#if viewing}
  <UserGroups uid={viewing} onClose={() => (viewing = null)} />
{/if}
{#if importing}
  <ImportUsers onClose={() => (importing = false)} onDone={reload} />
{/if}
{#if cleaningUp}
  <ExpiredAccounts onClose={() => (cleaningUp = false)} onChanged={reload} />
{/if}

<style>
  .tag.expired { background: #fbeceb; color: var(--danger); }
  .filters { margin-bottom: 1rem; flex-wrap: wrap; gap: 0.4rem; }
  .filters button { padding: 0.25rem 0.7rem; font-size: 0.88rem; border-radius: 999px; }
  .filters .refresh { margin-left: auto; border-radius: var(--radius); }
  td.overdue { color: var(--danger); }
</style>
