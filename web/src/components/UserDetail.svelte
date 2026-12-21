<script>
  import { tick } from 'svelte'
  import { api } from '../lib/api.js'
  import { app } from '../lib/store.svelte.js'
  import { t, i18n } from '../lib/i18n.svelte.js'
  import ActivationLink from './ActivationLink.svelte'
  import { formatExpiry } from '../lib/activation.js'

  let { user: opened, onClose, onEdit, onRename, onChanged } = $props()
  // The dialog shows the user as the list had it and can fetch it anew
  // ("Refresh"), so its own copy is state.
  let user = $state(opened)
  // Renaming the admin's own entry would leave admin dn pointing at nothing,
  // and locking it would shut the admin out. The server refuses both.
  const isAdminEntry = (app.meta?.adminUid || '').toLowerCase() === opened.uid.toLowerCase()
  let groups = $state([])
  const activationEnabled = !!app.meta?.activationEnabled
  let activation = $state(null) // freshly issued { token, expires }
  let issuing = $state(false)
  let error = $state('')
  // A locked account keeps its password but cannot log in. The list behind
  // this dialog is refreshed through onChanged; this is the dialog's own view.
  let locked = $state(!!opened.locked)
  let locking = $state(false)
  let refreshing = $state(false)
  let linkBox = $state(null) // the box showing a freshly issued link

  async function toggleLock() {
    const question = locked
      ? t('Konto "{uid}" entsperren? Das Passwort von vor der Sperre gilt dann wieder.', { uid: user.uid })
      : t('Konto "{uid}" sperren? Anmelden ist dann nicht mehr möglich, weder hier noch bei Anwendungen, die das Verzeichnis nutzen. Das Passwort bleibt erhalten und gilt nach dem Entsperren wieder.', { uid: user.uid })
    if (!confirm(question)) return
    locking = true
    error = ''
    try {
      await api.post(`/users/${user.uid}/${locked ? 'unlock' : 'lock'}`)
      locked = !locked
      onChanged?.()
    } catch (err) {
      error = err.message || t('Fehlgeschlagen.')
    } finally {
      locking = false
    }
  }
  // What the directory notes about an outstanding link (activation marker attribute);
  // a link issued just now in this dialog is newer than what the list loaded.
  const markerEnabled = !!app.meta?.activationMarker
  const pending = $derived(
    !markerEnabled ? null
      : activation ? { expires: activation.expires, expired: false }
        : user.pendingActivation || null)

  // A new link replaces whatever the user could log in with before -- their
  // password or an earlier link -- which is why it asks first.
  async function issueActivation() {
    let question = t('Neuen Aktivierungslink für "{uid}" erzeugen? Das bisherige Passwort und ein früherer Link werden sofort ungültig.', { uid: user.uid })
    if (locked) question += ' ' + t('Das Konto wird dabei entsperrt.')
    if (!confirm(question)) return
    issuing = true
    error = ''
    try {
      activation = await api.post(`/users/${user.uid}/activation`)
      locked = false // the link replaced what the lock was kept in
      onChanged?.()
      // The button sits at the bottom of the dialog, the link at its top.
      await tick()
      linkBox?.closest('.modal')?.scrollTo({ top: 0, behavior: 'smooth' })
    } catch (err) {
      error = err.message || t('Fehlgeschlagen.')
    } finally {
      issuing = false
    }
  }
  // Fetches the user anew: has the link been redeemed, was the account
  // locked elsewhere? The list behind the dialog follows.
  async function refresh() {
    refreshing = true
    error = ''
    try {
      const fresh = await api.get(`/users/${user.uid}`)
      user = fresh
      locked = !!fresh.locked
      // A link issued here that the directory no longer notes as outstanding
      // was redeemed or replaced: it is of no use to anyone any more.
      if (activation && markerEnabled && !fresh.pendingActivation) activation = null
      onChanged?.()
    } catch (err) {
      error = err.message || t('Fehlgeschlagen.')
    } finally {
      refreshing = false
    }
  }
  const userAttrs = app.meta?.userAttrs || []
  const attrLabel = (a) => (i18n.lang === 'de' ? a.labelDe : a.labelEn) || a.attr
  // Show the configured option's label instead of the raw LDAP value; an
  // unrecognized stored value (set before Options existed, or by another
  // tool) falls back to showing it as-is.
  const extraDisplay = (a, v) => {
    const o = (a.options || []).find((o) => o.value === v)
    return o ? (i18n.lang === 'de' ? o.labelDe : o.labelEn) || o.value : v
  }
  // uid and cn are the identical value when the directory names entries by cn.
  const idAttrIsCN = app.meta?.userIdAttr === 'cn'

  $effect(() => {
    api.get(`/users/${user.uid}/groups`).then((g) => (groups = g)).catch(() => {})
  })

  function isPrimary(g) {
    return user.posix && g.gidNumber === user.posix.gidNumber
  }
</script>

<div class="modal-backdrop" onclick={onClose}>
  <div class="modal detail" onclick={(e) => e.stopPropagation()}>
    <div class="spread">
      <h2>{t('Benutzer: {uid}', { uid: user.uid })}</h2>
      <button onclick={refresh} disabled={refreshing}>{refreshing ? t('Lädt …') : t('Aktualisieren')}</button>
    </div>

    {#if activation}
      <!-- First thing in the dialog and hard to miss: the link is what the
           admin came for, and it is shown only now. -->
      <div class="panel new-link" bind:this={linkBox}>
        <h3>{t('Neuer Aktivierungslink')}</h3>
        <ActivationLink uid={user.uid} {activation} />
      </div>
    {/if}

    <div class="panel">
      <table>
        <tbody>
          <tr><th>{idAttrIsCN ? 'cn' : 'uid'}</th><td>{user.uid}</td></tr>
          <tr><th>{t('Vorname')}</th><td>{user.givenName || '—'}</td></tr>
          <tr><th>{t('Nachname (sn)')}</th><td>{user.sn || '—'}</td></tr>
          {#if !idAttrIsCN}
            <tr><th>{t('Name (cn)')}</th><td>{user.cn || '—'}</td></tr>
          {/if}
          <tr><th>{t('Anzeigename')}</th><td>{user.displayName || '—'}</td></tr>
          {#if user.posix}
            <tr><th>uidNumber</th><td>{user.posix.uidNumber}</td></tr>
            <tr><th>gidNumber</th><td>{user.posix.gidNumber}</td></tr>
            <tr><th>homeDirectory</th><td>{user.posix.homeDirectory}</td></tr>
            <tr><th>loginShell</th><td>{user.posix.loginShell}</td></tr>
            {#if user.posix.gecos}<tr><th>gecos</th><td>{user.posix.gecos}</td></tr>{/if}
          {/if}
          {#if user.mail}
            <tr><th>{t('Mail')}</th><td>{user.mail.mail || '—'}</td></tr>
            {#if user.mail.aliases?.length}
              <tr><th>{t('Mail-Aliase')}</th><td>{user.mail.aliases.join(', ')}</td></tr>
            {/if}
          {/if}
          {#each userAttrs as a (a.attr)}
            {#if user.extra?.[a.attr] || a.default}
              <tr><th>{attrLabel(a)}</th><td>{extraDisplay(a, user.extra?.[a.attr] || a.default)}</td></tr>
            {/if}
          {/each}
          {#if locked}
            <tr>
              <th>{t('Status')}</th>
              <td>
                <span class="error" style="margin:0">{t('Gesperrt')}</span>
                <div class="muted">{t('Anmelden ist nicht möglich. Entsperren macht das Passwort von vor der Sperre wieder gültig; ein neues Passwort oder ein neuer Link hebt die Sperre ebenfalls auf.')}</div>
              </td>
            </tr>
          {/if}
          {#if pending}
            <tr>
              <th>{t('Aktivierung')}</th>
              <td>
                {#if pending.expired}
                  <span class="error" style="margin:0">{t('Nicht aktiviert, Link abgelaufen am {date}', { date: formatExpiry(pending.expires, i18n.lang) })}</span>
                  <div class="muted">{t('Mit diesem Konto kann sich niemand anmelden. Neuen Link erzeugen, ein Passwort setzen oder den Benutzer löschen.')}</div>
                {:else}
                  {t('Nicht aktiviert, Link gültig bis {date}', { date: formatExpiry(pending.expires, i18n.lang) })}
                {/if}
              </td>
            </tr>
          {:else if user.activatedAt}
            <tr>
              <th>{t('Aktivierung')}</th>
              <td title={user.activatedAt}>{t('Aktiviert am {date}', { date: formatExpiry(user.activatedAt, i18n.lang) })}</td>
            </tr>
          {:else if activationEnabled && !markerEnabled}
            <!-- Without the marker there is nothing to show, and saying so
                 beats a row that is silently missing. -->
            <tr>
              <th>{t('Aktivierung')}</th>
              <td class="muted">{t('Nicht erfasst. Ob ein Aktivierungslink noch offen ist, zeigt weft nur, wenn in weft.conf „marker attribute“ gesetzt ist.')}</td>
            </tr>
          {/if}
        </tbody>
      </table>
    </div>

    <h2 style="margin-top:1.2rem; font-size:1rem">{t('Gruppen')}</h2>
    <div class="panel">
      {#if groups.length === 0}
        <p class="muted">{t('Keine.')}</p>
      {:else}
        {#each groups as g (g.cn)}
          <span class="tag" style="margin-right:0.4rem">{g.cn}{#if isPrimary(g)} ({t('Primär')}){/if}</span>
        {/each}
      {/if}
    </div>

    {#if error}<p class="error">{error}</p>{/if}

    <div class="modal-actions detail-actions">
      <div class="action-row">
        {#if activationEnabled}
          <button onclick={issueActivation} disabled={issuing}>{activation ? t('Neuen Link erzeugen') : t('Aktivierungslink erzeugen')}</button>
        {/if}
        {#if !isAdminEntry}
          <button onclick={toggleLock} disabled={locking}>{locked ? t('Entsperren') : t('Sperren')}</button>
          <button onclick={() => onRename(user)}>{t('Umbenennen')}</button>
        {/if}
        <button onclick={() => onEdit(user)}>{t('Bearbeiten')}</button>
      </div>
      <div class="close-row">
        <button class="primary" onclick={onClose}>{t('Schließen')}</button>
      </div>
    </div>
  </div>
</div>

<style>
  .new-link {
    border: 2px solid var(--accent);
    background: #eef6f1;
    margin-bottom: 1rem;
  }
  .new-link h3 { margin: 0 0 0.6rem; font-size: 1.05rem; color: var(--accent); }

  /* Wide enough for the four actions below to share one line, in both
     languages and with the longer "Entsperren". */
  .modal.detail { max-width: 660px; }
  /* The actions share one line; "Close" always has a line of its own below
     them, so it sits in the same place whatever else is offered. Where the
     dialog is too narrow for one line (a phone), the actions wrap rather than
     run out of the dialog. */
  .detail-actions { flex-direction: column; align-items: stretch; flex-wrap: nowrap; }
  .action-row, .close-row { display: flex; gap: 0.5rem; justify-content: flex-end; }
  .action-row { flex-wrap: wrap; }
  .action-row button { white-space: nowrap; }
</style>
