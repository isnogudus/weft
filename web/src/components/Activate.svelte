<script>
  // The page an activation link opens. It works without a session: uid and
  // token come from the URL fragment, and nothing is sent until the button is
  // pressed -- mail scanners and link previews fetch URLs, and a link that
  // activated on load would be used up (and its password shown to a bot)
  // before a human ever saw it.
  import { api } from '../lib/api.js'
  import { t } from '../lib/i18n.svelte.js'
  import { copyText, isCompleteToken, parseActivationFragment } from '../lib/activation.js'
  import LangSwitch from './LangSwitch.svelte'

  const { uid, token } = parseActivationFragment(window.location.hash)

  let busy = $state(false)
  let error = $state('')
  let status = $state(0) // HTTP status of the last failed attempt
  let password = $state('')
  let copied = $state(false)
  let copyFailed = $state(false)

  async function activate() {
    if (busy) return
    busy = true
    error = ''
    status = 0
    try {
      const res = await api.post('/activate', { uid, token })
      password = res.password
      // The link is used up; take the token out of the address bar and the
      // history entry.
      history.replaceState(null, '', window.location.pathname)
    } catch (err) {
      status = err.status || 0
      if (err.status === 401) error = t('Dieser Link ist ungültig oder wurde bereits verwendet.')
      else if (err.status === 410) error = t('Dieser Link ist abgelaufen.')
      else if (err.status === 429) error = t('Zu viele Versuche. Bitte später erneut.')
      else if (err.status === 404) error = t('Aktivierungslinks sind auf diesem Server nicht eingerichtet.')
      else error = err.message || t('Fehlgeschlagen.')
    } finally {
      busy = false
    }
  }

  async function copy() {
    copied = await copyText(password)
    copyFailed = !copied
    if (copied) setTimeout(() => (copied = false), 2000)
  }

  // An invalid, used-up or expired link will not get better by retrying;
  // anything else (rate limit, directory down) might.
  const final = $derived(status === 401 || status === 410 || status === 404)
</script>

<div class="center-page">
  <div class="panel card">
    <div class="spread">
      <h1>weft</h1>
      <LangSwitch />
    </div>

    {#if password}
      <h2>{t('Konto {uid} ist aktiviert', { uid })}</h2>
      <p>{t('Ihr Passwort:')}</p>
      <p class="password" data-testid="password">{password}</p>
      <p class="muted">{t('Die Punkte gehören zum Passwort.')}</p>
      <button type="button" class="primary" style="width:100%" onclick={copy}>
        {copied ? t('Kopiert') : t('Passwort kopieren')}
      </button>
      {#if copyFailed}<p class="error">{t('Kopieren fehlgeschlagen. Bitte das Passwort abschreiben.')}</p>{/if}
      <p class="error">{t('Das Passwort wird nicht noch einmal angezeigt. Bitte jetzt notieren oder im Passwortmanager speichern.')}</p>
      <p class="muted">{t('Nach der Anmeldung können Sie es unter „Passwort ändern“ durch ein eigenes ersetzen.')}</p>
      <p style="margin-bottom:0"><a href="/">{t('Weiter zur Anmeldung')}</a></p>
    {:else if !uid || !isCompleteToken(token)}
      <h2>{t('Konto aktivieren')}</h2>
      <p class="error">{t('Dieser Link ist unvollständig. Bitte den Link vollständig aus der Nachricht kopieren.')}</p>
      <p style="margin-bottom:0"><a href="/">{t('Zur Anmeldung')}</a></p>
    {:else}
      <h2>{t('Konto {uid} aktivieren', { uid })}</h2>
      <p class="muted">{t('Mit der Aktivierung wird ein Passwort für Sie erzeugt und einmalig angezeigt. Der Link ist danach verbraucht.')}</p>
      {#if error}<p class="error">{error}</p>{/if}
      {#if final}
        {#if status !== 404}<p class="muted">{t('Bitte bei der Administration einen neuen Link anfordern.')}</p>{/if}
        <p style="margin-bottom:0"><a href="/">{t('Zur Anmeldung')}</a></p>
      {:else}
        <button type="button" class="primary" style="width:100%" onclick={activate} disabled={busy}>
          {busy ? t('Aktiviere …') : t('Konto aktivieren')}
        </button>
      {/if}
    {/if}
  </div>
</div>

<style>
  .password {
    font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
    font-size: 1.6rem;
    letter-spacing: 0.05em;
    text-align: center;
    user-select: all;
    background: #eef2f0;
    border-radius: var(--radius);
    padding: 0.8rem 0.5rem;
    margin: 0.4rem 0;
    overflow-wrap: anywhere;
  }
</style>
