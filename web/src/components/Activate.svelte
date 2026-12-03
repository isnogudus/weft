<script>
  // The page an activation link opens. It works without a session: uid and
  // token come from the URL fragment, and nothing is sent until the button is
  // pressed -- mail scanners and link previews fetch URLs, and a link that
  // activated on load would be used up (and its password shown to a bot)
  // before a human ever saw it.
  //
  // For the same reason the page looks the same for every well-formed link:
  // whether one is still good is only learned by redeeming it, so opening
  // links tells nobody anything. Once the server has refused a link, the
  // page shows that and nothing else.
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
      else if (err.status === 403) error = t('Das Verzeichnis hat das Setzen Ihres Passworts abgelehnt.')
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
      <h2>{t('Aktivierung nicht möglich')}</h2>
      <p class="alert" role="alert">{t('Dieser Link ist unvollständig.')}</p>
      <p>{t('Bitte den Link vollständig aus der Nachricht kopieren und erneut öffnen.')}</p>
      <p style="margin-bottom:0"><a href="/">{t('Zur Anmeldung')}</a></p>
    {:else if final}
      <!-- Nothing but the verdict: the explanation of what activating does
           would only bury it, and there is nothing left to press. -->
      <h2>{t('Aktivierung nicht möglich')}</h2>
      <p class="alert" role="alert">{error}</p>
      {#if status === 401}
        <p>{t('Wenn Sie Ihr Konto schon aktiviert haben, melden Sie sich mit Ihrem Passwort an. Andernfalls fordern Sie bitte bei der Administration einen neuen Link an.')}</p>
      {:else if status === 410}
        <p>{t('Bitte bei der Administration einen neuen Link anfordern.')}</p>
      {/if}
      <p style="margin-bottom:0"><a href="/">{t('Zur Anmeldung')}</a></p>
    {:else if status === 403}
      <!-- The link was accepted and the directory then refused the write: not
           the link's fault and nothing the user can fix, but worth another try
           once the administrator has. -->
      <h2>{t('Aktivierung derzeit nicht möglich')}</h2>
      <p class="alert" role="alert">{error}</p>
      <p>{t('Ihr Link ist in Ordnung und bleibt gültig. Bitte geben Sie der Administration Bescheid: Dem Konto fehlt im Verzeichnis das Recht, das eigene Passwort zu setzen. Versuchen Sie es danach erneut.')}</p>
      <button type="button" class="primary" style="width:100%" onclick={activate} disabled={busy}>
        {busy ? t('Aktiviere …') : t('Erneut versuchen')}
      </button>
    {:else}
      <h2>{t('Konto {uid} aktivieren', { uid })}</h2>
      {#if error}<p class="alert" role="alert">{error}</p>{/if}
      <p class="muted">{t('Mit der Aktivierung wird ein Passwort für Sie erzeugt und einmalig angezeigt. Der Link ist danach verbraucht.')}</p>
      <button type="button" class="primary" style="width:100%" onclick={activate} disabled={busy}>
        {busy ? t('Aktiviere …') : t('Konto aktivieren')}
      </button>
    {/if}
  </div>
</div>

<style>
  /* The verdict on a link has to be impossible to overlook. */
  .alert {
    background: #fbeceb;
    border: 1px solid var(--danger);
    border-radius: var(--radius);
    color: var(--danger);
    font-size: 1.05rem;
    font-weight: 600;
    padding: 0.8rem 0.9rem;
    margin: 0.6rem 0 0.9rem;
  }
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
