<script>
  import { api, suggestPassword } from '../lib/api.js'
  import { fetchAllUsers } from '../lib/batch.js'
  import { app } from '../lib/store.svelte.js'
  import { t, i18n } from '../lib/i18n.svelte.js'
  import ActivationLink from './ActivationLink.svelte'
  import {
    nextTestUserNumber, testUserExtra, testUserMail, testUserMailDomain, testUserUid, testUserUidPrefix,
  } from '../lib/testUserData.js'

  let { user, onClose, onSaved } = $props()
  const isNew = !user.uid
  let showPw = $state(false)
  // When the directory's naming attribute is cn, the RDN value must be one of
  // the entry's own cn values (LDAP constraint) -- server-side, cn is forced
  // to equal the identifier regardless of what's submitted (see
  // service.collapseCNToUID), so there is no independently meaningful,
  // separately editable cn/display-name field in this mode.
  const idAttrIsCN = app.meta?.userIdAttr === 'cn'

  let uid = $state(user.uid || '')
  let cn = $state(user.cn || '')
  let sn = $state(user.sn || '')
  let givenName = $state(user.givenName || '')
  let displayName = $state(user.displayName || '')
  let password = $state('')
  // New users get an activation link instead of a password when the server
  // has activation links configured; "set a password" stays available.
  const activationEnabled = !!app.meta?.activationEnabled
  let credential = $state(activationEnabled ? 'link' : 'password') // link | password
  // Set once the user was created with a link: the dialog then shows the link
  // instead of the form, since this is the only time it can be shown.
  let issued = $state(null) // { uid, activation }

  let hasPosix = $state(!!user.posix)
  let uidNumber = $state(user.posix?.uidNumber || '')
  let primaryGroup = $state('')
  let homeDirectory = $state(user.posix?.homeDirectory || '')
  let loginShell = $state(user.posix?.loginShell || '')
  let gecos = $state(user.posix?.gecos || '')

  let hasMail = $state(!!user.mail)
  let mail = $state(user.mail?.mail || '')
  let aliases = $state((user.mail?.aliases || []).join('\n'))

  const userAttrs = app.meta?.userAttrs || []
  // An attribute with a configured default shows that option while the entry
  // has no value. A new user gets it written; for an existing user such a
  // preselected default is not written back (see buildPayload), so editing
  // something else leaves the entry untouched.
  const defaulted = new Set(userAttrs.filter((a) => a.default && !user.extra?.[a.attr]).map((a) => a.attr))
  let extra = $state({
    ...Object.fromEntries(userAttrs.filter((a) => defaulted.has(a.attr)).map((a) => [a.attr, a.default])),
    ...(user.extra || {}),
  })
  const attrLabel = (a) => (i18n.lang === 'de' ? a.labelDe : a.labelEn) || a.attr
  const optionLabel = (o) => (i18n.lang === 'de' ? o.labelDe : o.labelEn) || o.value
  // A value stored before Options was configured (or set by another tool)
  // may not match any entry -- keep it as an extra, clearly-marked option
  // instead of silently switching it to the first configured one on save.
  const isKnownOption = (a, v) => (a.options || []).some((o) => o.value === (v ?? ''))

  let groups = $state([])
  let error = $state('')
  let busy = $state(false)

  const meta = app.meta

  $effect(() => {
    api.get('/groups').then((gs) => {
      groups = gs
      if (!primaryGroup) {
        // preselect group matching current gid, else default
        const match = gs.find((g) => g.gidNumber === user.posix?.gidNumber)
        primaryGroup = match ? match.cn : meta.primaryGroup
      }
    }).catch(() => {})
  })

  function buildPayload() {
    const p = {
      cn: idAttrIsCN ? uid : cn,
      sn,
      givenName: givenName || '',
      displayName: displayName || '',
    }
    if (hasPosix) {
      p.posix = {
        uidNumber: uidNumber ? Number(uidNumber) : 0,
        gidNumber: 0,
        primaryGroup,
        homeDirectory: homeDirectory || '',
        loginShell: loginShell || '',
        gecos: gecos || '',
      }
    }
    if (hasMail) {
      p.mail = {
        mail,
        aliases: aliases.split('\n').map((s) => s.trim()).filter(Boolean),
      }
    }
    if (userAttrs.length) {
      p.extra = {}
      for (const a of userAttrs) {
        const v = extra[a.attr] || ''
        const untouchedDefault = !isNew && defaulted.has(a.attr) && v === a.default && !a.required
        p.extra[a.attr] = untouchedDefault ? '' : v
      }
    }
    return p
  }

  async function submit(e) {
    e.preventDefault()
    error = ''
    busy = true
    try {
      if (isNew && credential === 'link') {
        const created = await api.post('/users', { uid, ...buildPayload() })
        if (created.activation) {
          issued = { uid: created.uid, activation: created.activation }
          return // keep the dialog open to show the link
        }
      } else if (isNew) {
        if (!password) throw new Error(t('Bitte ein Passwort eingeben oder eines vorschlagen lassen.'))
        if (password.length > (meta.maxPasswordLength ?? 72)) {
          throw new Error(t('Passwort: höchstens {n} Zeichen.', { n: meta.maxPasswordLength }))
        }
        await api.post('/users', { uid, password, ...buildPayload() })
      } else {
        await api.put('/users/' + user.uid, buildPayload())
      }
      onSaved()
    } catch (err) {
      error = err.message || t('Speichern fehlgeschlagen.')
    } finally {
      busy = false
    }
  }

  // Test data for a single new user, from the generator the import wizard
  // uses for whole blocks (enable_test_user_generator). It only fills what is
  // still empty, so it can be pressed again once the name is in.
  const testData = isNew && !!meta?.testUserGenerator
  const idLabel = idAttrIsCN ? 'cn' : 'uid'
  // Parent of the test domains (test_user_mail_domain): a test user's address
  // is in the domain of their state, e.g. bayern.<parent>.
  const testMailDomain = meta?.testUserMailDomain || ''
  let filling = $state(false)
  let testNote = $state('')

  // The next free running number among the existing test users of this name;
  // 0 if the directory cannot be asked -- the server still refuses a taken uid.
  async function nextTestNumber(given, surname) {
    try {
      const users = await fetchAllUsers(api.get, new URLSearchParams({ q: testUserUidPrefix(given, surname) }).toString())
      return nextTestUserNumber(given, surname, users.map((u) => u.uid))
    } catch {
      return 0
    }
  }

  async function fillTestData() {
    if (filling) return
    filling = true
    error = ''
    testNote = ''
    try {
      const made = testUserExtra(userAttrs)
      for (const attr of Object.keys(made)) {
        if (!extra[attr]) extra[attr] = made[attr]
      }
      const given = givenName.trim()
      const surname = sn.trim()
      if (!given || !surname) {
        testNote = testMailDomain
          ? t('Für {id}, Anzeigename und Mail-Adresse zuerst Vor- und Nachname eintragen, dann noch einmal einfüllen.', { id: idLabel })
          : t('Für {id} und Anzeigename zuerst Vor- und Nachname eintragen, dann noch einmal einfüllen.', { id: idLabel })
        return
      }
      if (!idAttrIsCN && !cn.trim()) cn = `${given} ${surname}`
      if (!uid.trim()) uid = testUserUid(given, surname, await nextTestNumber(given, surname))
      if (testMailDomain && !mail.trim()) {
        // The state the form now shows, if st is one of the attributes.
        const state = userAttrs.some((a) => a.attr === 'st') ? extra.st : ''
        mail = testUserMail(given, surname, testUserMailDomain(state, testMailDomain))
        hasMail = true
      }
    } finally {
      filling = false
    }
  }

  async function suggest() {
    error = ''
    try {
      password = await suggestPassword()
      showPw = true
    } catch (err) {
      error = err.message || t('Fehlgeschlagen.')
    }
  }
</script>

{#if issued}
  <!-- The user exists; closing must refresh the list, whichever way it happens. -->
  <div class="modal-backdrop" onclick={onSaved}>
    <div class="modal" onclick={(e) => e.stopPropagation()}>
      <h2>{t('Benutzer {uid} angelegt', { uid: issued.uid })}</h2>
      <ActivationLink uid={issued.uid} activation={issued.activation} />
      <div class="modal-actions">
        <button class="primary" type="button" onclick={onSaved}>{t('Schließen')}</button>
      </div>
    </div>
  </div>
{:else}
<div class="modal-backdrop" onclick={onClose}>
  <form class="modal" onclick={(e) => e.stopPropagation()} onsubmit={submit}>
    <h2>{isNew ? t('Neuer Benutzer') : t('Benutzer {uid} bearbeiten', { uid: user.uid })}</h2>

    {#if testData}
      <div class="row" style="margin-bottom:0.8rem">
        <button type="button" onclick={fillTestData} disabled={filling} style="white-space:nowrap">{t('Testdaten einfüllen')}</button>
        <span class="muted">{testNote || (testMailDomain
          ? t('Füllt leere Felder: {id}, Anzeigename und Mail-Adresse aus Vor- und Nachname, Zufallswerte für die weiteren Attribute.', { id: idLabel })
          : t('Füllt leere Felder: {id} und Anzeigename aus Vor- und Nachname, Zufallswerte für die weiteren Attribute.', { id: idLabel }))}</span>
      </div>
    {/if}
    {#if isNew}
      <label><span>{idAttrIsCN ? 'cn' : 'uid'}</span><input bind:value={uid} placeholder="z. B. jdoe" /></label>
    {/if}
    <div class="row">
      <label style="flex:1"><span>{t('Vorname (givenName)')}</span><input bind:value={givenName} /></label>
      <label style="flex:1"><span>{t('Nachname (sn) *')}</span><input bind:value={sn} /></label>
    </div>
    {#if !idAttrIsCN}
      <label><span>{t('Anzeigename (cn) *')}</span><input bind:value={cn} /></label>
    {/if}
    <label><span>displayName</span><input bind:value={displayName} /></label>
    {#if isNew}
      {#if activationEnabled}
        <fieldset>
          <legend>{t('Zugang')}</legend>
          <label style="margin-bottom:0.4rem"><input type="radio" bind:group={credential} value="link" style="width:auto" /> {t('Aktivierungslink erzeugen')}</label>
          <label style="margin-bottom:0"><input type="radio" bind:group={credential} value="password" style="width:auto" /> {t('Passwort festlegen')}</label>
          {#if credential === 'link'}
            <p class="muted" style="margin:0.6rem 0 0">{t('Der Benutzer bekommt kein Passwort. Nach dem Anlegen wird ein Link angezeigt, über den er sich selbst eines erzeugt.')}</p>
          {/if}
        </fieldset>
      {/if}
      {#if credential === 'password'}
        <label><span>{t('Passwort *')}</span>
          <span class="row" style="gap:0.4rem">
            <input type={showPw ? 'text' : 'password'} bind:value={password} style="flex:1" />
            <button type="button" onclick={suggest} title={t('Passwort vorschlagen')}>{t('Vorschlagen')}</button>
          </span>
        </label>
      {/if}
    {/if}

    <fieldset>
      <legend><label style="margin:0"><input type="checkbox" bind:checked={hasPosix} style="width:auto" /> {t('POSIX-Profil (Shell-Account)')}</label></legend>
      {#if hasPosix}
        <div class="row">
          <label style="flex:1"><span>{t('uidNumber (leer = automatisch)')}</span><input type="number" bind:value={uidNumber} placeholder="auto" /></label>
          <label style="flex:1">
            <span>{t('Primärgruppe (gidNumber)')}</span>
            <select bind:value={primaryGroup}>
              {#each groups as g (g.cn)}<option value={g.cn}>{g.cn} ({g.gidNumber})</option>{/each}
            </select>
          </label>
        </div>
        <label><span>homeDirectory</span><input bind:value={homeDirectory} placeholder={meta.homeTemplate} /></label>
        <label><span>loginShell</span><input bind:value={loginShell} placeholder={meta.defaultShell} /></label>
        <label><span>gecos</span><input bind:value={gecos} /></label>
      {/if}
    </fieldset>

    <fieldset>
      <legend><label style="margin:0"><input type="checkbox" bind:checked={hasMail} style="width:auto" /> {t('Mail-Profil')}</label></legend>
      {#if hasMail}
        <label><span>{t('Primäradresse ({attr})', { attr: meta.mailAttr })}</span><input bind:value={mail} placeholder="user@example.org" /></label>
        <label><span>{t('Aliase (eine pro Zeile)')}</span><textarea rows="3" bind:value={aliases}></textarea></label>
      {/if}
    </fieldset>

    {#if userAttrs.length}
      <fieldset>
        <legend>{t('Weitere Attribute')}</legend>
        {#each userAttrs as a (a.attr)}
          <label><span>{attrLabel(a)}{a.required ? ' *' : ''}</span>
            {#if a.options?.length}
              <select bind:value={extra[a.attr]}>
                {#if !isKnownOption(a, extra[a.attr])}
                  <option value={extra[a.attr] ?? ''}>{t('Aktueller Wert (nicht in der Liste): {v}', { v: extra[a.attr] || '—' })}</option>
                {/if}
                {#each a.options as o (o.value)}<option value={o.value}>{optionLabel(o)}</option>{/each}
              </select>
            {:else}
              <input bind:value={extra[a.attr]} />
            {/if}
          </label>
        {/each}
      </fieldset>
    {/if}

    {#if error}<p class="error">{error}</p>{/if}
    <div class="modal-actions">
      <button type="button" onclick={onClose}>{t('Abbrechen')}</button>
      <button class="primary" type="submit" disabled={busy}>{isNew ? t('Anlegen') : t('Speichern')}</button>
    </div>
  </form>
</div>
{/if}
