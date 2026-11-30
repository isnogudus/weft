<script>
  // Renames a user (changes the uid, or the cn where that names entries).
  // An outstanding activation link does not survive a rename -- the uid is
  // part of what the link is derived from. Where the directory records pending
  // activations the server issues a new link, which is then shown here, since
  // this is the only time it can be shown.
  import { api } from '../lib/api.js'
  import { app } from '../lib/store.svelte.js'
  import { t } from '../lib/i18n.svelte.js'
  import ActivationLink from './ActivationLink.svelte'

  // onDone runs once the rename went through: the list is stale from then on.
  let { user, onClose, onDone } = $props()

  const idLabel = app.meta?.userIdAttr === 'cn' ? 'cn' : 'uid'
  const activationEnabled = !!app.meta?.activationEnabled
  const markerEnabled = !!app.meta?.activationMarker
  const pending = markerEnabled && user.pendingActivation && !user.pendingActivation.expired

  let newUid = $state(user.uid)
  // Applications that key their accounts on the uid see a rename as one
  // account deleted and another created; the admin has to say they checked.
  let acknowledged = $state(false)
  let busy = $state(false)
  let error = $state('')
  let renamed = $state(null) // { uid, activation, activationLost }

  const unchanged = $derived(newUid.trim() === user.uid)

  async function submit(e) {
    e.preventDefault()
    if (busy || unchanged || !acknowledged) return
    const target = newUid.trim()
    busy = true
    error = ''
    try {
      const res = await api.post(`/users/${user.uid}/rename`, { newUid: target })
      if (res.activation || res.activationLost) {
        // Keep the dialog open: there is a link to hand on, or one to make up for.
        renamed = { uid: target, activation: res.activation, activationLost: res.activationLost }
        return
      }
      onDone()
    } catch (err) {
      error = err.message || t('Fehlgeschlagen.')
    } finally {
      busy = false
    }
  }
</script>

{#if renamed}
  <div class="modal-backdrop" onclick={onDone}>
    <div class="modal" onclick={(e) => e.stopPropagation()}>
      <h2>{t('{old} heißt jetzt {new}', { old: user.uid, new: renamed.uid })}</h2>
      {#if renamed.activation}
        <p class="muted">{t('Der bisherige Aktivierungslink ist mit dem alten Namen ungültig geworden. Hier ist der neue.')}</p>
        <ActivationLink uid={renamed.uid} activation={renamed.activation} />
      {:else}
        <p class="error">{t('Der bisherige Aktivierungslink ist ungültig geworden, und ein neuer konnte nicht erzeugt werden. Bitte in den Benutzerdetails einen neuen Link erzeugen.')}</p>
      {/if}
      <div class="row" style="justify-content:flex-end">
        <button class="primary" type="button" onclick={onDone}>{t('Schließen')}</button>
      </div>
    </div>
  </div>
{:else}
  <div class="modal-backdrop" onclick={onClose}>
    <form class="modal" onclick={(e) => e.stopPropagation()} onsubmit={submit} style="max-width:460px">
      <h2>{t('Benutzer {uid} umbenennen', { uid: user.uid })}</h2>
      <label><span>{t('Neuer Name ({attr})', { attr: idLabel })}</span>
        <input bind:value={newUid} autofocus autocomplete="off" autocapitalize="off" spellcheck="false" />
      </label>
      <p class="error">{t('Vorsicht: Für Anwendungen, die das Verzeichnis nutzen, ist das meist ein neues Konto, und das alte ist gelöscht. Was dort am alten Namen hängt (Postfach, Dateien, Berechtigungen), wandert nicht mit.')}</p>
      <p class="muted">{t('Im Verzeichnis selbst bleiben Passwort und Gruppen erhalten. Der Benutzer meldet sich danach mit dem neuen Namen an.')}</p>
      {#if user.posix?.homeDirectory}
        <p class="muted">{t('homeDirectory bleibt {dir} und lässt sich unter „Bearbeiten“ anpassen.', { dir: user.posix.homeDirectory })}</p>
      {/if}
      {#if pending}
        <p class="muted">{t('Der offene Aktivierungslink wird ungültig. Nach dem Umbenennen wird ein neuer angezeigt.')}</p>
      {:else if activationEnabled && !markerEnabled}
        <p class="muted">{t('Ein noch nicht eingelöster Aktivierungslink wird ungültig. Danach bei Bedarf in den Benutzerdetails einen neuen erzeugen.')}</p>
      {/if}
      <label><input type="checkbox" bind:checked={acknowledged} style="width:auto" /> {t('Ich habe geprüft, was am alten Namen hängt.')}</label>
      {#if error}<p class="error">{error}</p>{/if}
      <div class="row" style="justify-content:flex-end">
        <button type="button" onclick={onClose}>{t('Abbrechen')}</button>
        <button class="danger" type="submit" disabled={busy || unchanged || !newUid.trim() || !acknowledged}>{t('Umbenennen')}</button>
      </div>
    </form>
  </div>
{/if}
