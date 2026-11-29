<script>
  // Shows a freshly issued activation link to the admin: the link itself, how
  // long it stays valid, and a copy button. The token exists nowhere else in
  // usable form -- the directory only holds a hash of a value derived from it
  // -- so this is the one moment to pass the link on.
  import { i18n, t } from '../lib/i18n.svelte.js'
  import { activationLink, copyText, formatExpiry } from '../lib/activation.js'

  let { uid, activation } = $props()
  const link = $derived(activationLink(window.location.origin, uid, activation.token))
  let copied = $state(false)
  let copyFailed = $state(false)

  async function copy() {
    copied = await copyText(link)
    copyFailed = !copied
    if (copied) setTimeout(() => (copied = false), 2000)
  }
</script>

<p>{t('Aktivierungslink für {uid}:', { uid })}</p>
<div class="row" style="gap:0.4rem">
  <input class="link" readonly value={link} onfocus={(e) => e.target.select()} />
  <button type="button" class="primary" onclick={copy}>{copied ? t('Kopiert') : t('Kopieren')}</button>
</div>
{#if copyFailed}<p class="error">{t('Kopieren fehlgeschlagen. Bitte den Link markieren und von Hand kopieren.')}</p>{/if}
<p class="muted">
  {t('Gültig bis {date}.', { date: formatExpiry(activation.expires, i18n.lang) })}
  {t('Wer den Link öffnet, bekommt einmalig ein neues Passwort angezeigt; danach ist der Link verbraucht. Anmelden kann man sich mit dem Link selbst nicht.')}
</p>
<p class="error">{t('Der Link wird nur jetzt angezeigt. Geht er verloren, lässt sich in den Benutzerdetails ein neuer erzeugen.')}</p>

<style>
  .link {
    flex: 1;
    font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
    font-size: 0.8rem;
  }
</style>
