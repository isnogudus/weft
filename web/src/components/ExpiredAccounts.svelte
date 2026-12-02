<script>
  // Accounts whose activation link ran out before anyone redeemed it. Nobody
  // can log in to them, and weft does not clean them up by itself -- it has
  // no service account to do that with. This dialog lets the admin deal with
  // them in one go: issue new links, or delete the accounts.
  //
  // Locked accounts are listed but left alone: a new link would unlock them,
  // and someone locked them on purpose.
  import { api } from '../lib/api.js'
  import { i18n, t } from '../lib/i18n.svelte.js'
  import { activationLink, formatExpiry } from '../lib/activation.js'
  import { csvObjectUrl, LINKS_CSV } from '../lib/csv.js'
  import { fetchAllUsers, runEach } from '../lib/batch.js'

  // onChanged runs whenever accounts were changed, so the list behind the
  // dialog can refresh.
  let { onClose, onChanged } = $props()

  let users = $state([])
  let loading = $state(true)
  let error = $state('')
  let checked = $state({})    // uid -> selected
  let busy = $state('')       // '' | 'reissue' | 'delete'
  let progress = $state(0)
  let outcome = $state(null)  // { action, done, failed: [{ uid, error }], skipped }
  let linkUrl = $state('')

  const selectable = $derived(users.filter((u) => !u.locked))
  const lockedCount = $derived(users.length - selectable.length)
  const selected = $derived(selectable.filter((u) => checked[u.uid]))
  const allChecked = $derived(selectable.length > 0 && selected.length === selectable.length)

  async function load() {
    loading = true
    error = ''
    try {
      users = await fetchAllUsers(api.get, 'pending=expired')
      checked = Object.fromEntries(users.filter((u) => !u.locked).map((u) => [u.uid, true]))
    } catch (err) {
      error = err.message || t('Fehlgeschlagen.')
    } finally {
      loading = false
    }
  }

  function toggleAll(on) {
    checked = Object.fromEntries(selectable.map((u) => [u.uid, on]))
  }

  async function run(action, fn) {
    busy = action
    progress = 0
    error = ''
    const todo = selected
    const res = await runEach(todo, fn, (n) => (progress = n))
    outcome = {
      action,
      done: res.ok.length,
      failed: res.failed.map((f) => ({ uid: f.item.uid, error: f.error })),
      skipped: res.skipped.length,
    }
    busy = ''
    if (res.ok.length) onChanged?.()
    return res
  }

  async function reissue() {
    const res = await run('reissue', (u) => api.post(`/users/${u.uid}/activation`))
    if (res.ok.length) {
      linkUrl = csvObjectUrl([
        ['uid', 'link', 'expires'],
        ...res.ok.map(({ item, result }) =>
          [item.uid, activationLink(window.location.origin, item.uid, result.token), result.expires]),
      ])
    }
  }

  async function removeSelected() {
    if (!confirm(t('{n} Benutzer wirklich löschen? Das lässt sich nicht rückgängig machen.', { n: selected.length }))) return
    await run('delete', (u) => api.del('/users/' + u.uid))
  }

  // The links exist only in this dialog; a stray click on the backdrop must
  // not throw them away.
  function backdrop() {
    if (!busy && !linkUrl) close()
  }

  function close() {
    if (linkUrl) URL.revokeObjectURL(linkUrl)
    onClose()
  }

  $effect(() => { load() })
</script>

<div class="modal-backdrop" onclick={backdrop}>
  <div class="modal" onclick={(e) => e.stopPropagation()} style="max-width:720px">
    <h2>{t('Abgelaufene Aktivierungslinks')}</h2>

    {#if outcome}
      <p>
        {outcome.action === 'reissue'
          ? t('{n} neue Links ausgestellt.', { n: outcome.done })
          : t('{n} Benutzer gelöscht.', { n: outcome.done })}
      </p>
      {#if linkUrl}
        <p class="error">{t('Die Aktivierungslinks sind NUR JETZT abrufbar und werden nirgends gespeichert.')}</p>
        <p><a href={linkUrl} download={LINKS_CSV}><button class="primary" type="button">{t('Aktivierungslinks als CSV herunterladen ({n})', { n: outcome.done })}</button></a></p>
        <p class="muted">{t('Jeder Link zeigt beim Öffnen einmalig ein neues Passwort an und ist danach verbraucht. Anmelden kann man sich mit einem Link nicht.')}</p>
      {/if}
      {#if outcome.failed.length}
        <p class="error">{t('{n} fehlgeschlagen:', { n: outcome.failed.length })}</p>
        <ul class="failures">
          {#each outcome.failed as f (f.uid)}<li><strong>{f.uid}</strong>: {f.error}</li>{/each}
        </ul>
      {/if}
      {#if outcome.skipped}
        <p class="error">{t('{n} nicht mehr bearbeitet, weil die Sitzung abgelaufen ist.', { n: outcome.skipped })}</p>
      {/if}
      <div class="row" style="justify-content:flex-end">
        <button class="primary" type="button" onclick={close}>{t('Schließen')}</button>
      </div>
    {:else if loading}
      <p class="muted">{t('Lädt …')}</p>
    {:else}
      {#if error}<p class="error">{error}</p>{/if}
      {#if users.length === 0}
        <p class="muted">{t('Keine abgelaufenen Links.')}</p>
      {:else}
        <p class="muted">
          {t('Diese Konten wurden nie aktiviert, und ihr Link ist abgelaufen. Anmelden kann sich damit niemand. Ein neuer Link gibt dem Benutzer eine weitere Frist; Löschen entfernt das Konto.')}
        </p>
        <div class="panel list">
          <table>
            <thead>
              <tr>
                <th><input type="checkbox" checked={allChecked} onchange={(e) => toggleAll(e.target.checked)} disabled={!!busy || selectable.length === 0} style="width:auto" title={t('Alle auswählen')} /></th>
                <th>uid</th><th>{t('Name')}</th><th>{t('Mail')}</th><th>{t('Abgelaufen am')}</th>
              </tr>
            </thead>
            <tbody>
              {#each users as u (u.uid)}
                <tr>
                  <td><input type="checkbox" bind:checked={checked[u.uid]} disabled={!!busy || u.locked} style="width:auto" /></td>
                  <td><strong>{u.uid}</strong>{#if u.locked} <span class="tag locked">{t('Gesperrt')}</span>{/if}</td>
                  <td>{u.displayName || u.cn}</td>
                  <td>{u.mail?.mail || '—'}</td>
                  <td>{formatExpiry(u.pendingActivation?.expires, i18n.lang)}</td>
                </tr>
              {/each}
            </tbody>
          </table>
        </div>
        {#if lockedCount}
          <p class="muted">{t('Gesperrte Konten ({n}) bleiben hier unberührt: Ein neuer Link würde sie entsperren. Sie lassen sich einzeln über die Benutzerliste bearbeiten.', { n: lockedCount })}</p>
        {/if}
        {#if busy}
          <p class="muted">{t('{done} von {total} …', { done: progress, total: selected.length })}</p>
        {/if}
      {/if}
      <div class="row" style="justify-content:flex-end">
        <button type="button" onclick={close} disabled={!!busy}>{t('Schließen')}</button>
        {#if users.length}
          <button class="danger" type="button" onclick={removeSelected} disabled={!!busy || selected.length === 0}>{t('Löschen ({n})', { n: selected.length })}</button>
          <button class="primary" type="button" onclick={reissue} disabled={!!busy || selected.length === 0}>{t('Neue Links ausstellen ({n})', { n: selected.length })}</button>
        {/if}
      </div>
    {/if}
  </div>
</div>

<style>
  .list { max-height: 45vh; overflow: auto; margin-bottom: 0.8rem; }
  .tag.locked { background: #fbeceb; color: var(--danger); }
  .failures { font-size: 0.9rem; margin: 0 0 0.8rem; padding-left: 1.2rem; }
</style>
