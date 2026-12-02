<script>
  import { onMount } from 'svelte'
  import { api, setCsrf, configureSession } from './lib/api.js'
  import { app } from './lib/store.svelte.js'
  import { t } from './lib/i18n.svelte.js'
  import Login from './components/Login.svelte'
  import Setup from './components/Setup.svelte'
  import AdminApp from './components/AdminApp.svelte'
  import SelfService from './components/SelfService.svelte'
  import Activate from './components/Activate.svelte'
  import { isActivationPath } from './lib/activation.js'

  // An activation link opens the SPA at /activate (the server serves
  // index.html for every non-API path). That page needs neither a session nor
  // the directory status, so it is shown instead of the app, without booting.
  const activating = isActivationPath(window.location.pathname)

  // The pre-login status answers reachability only: whether the base structure
  // exists is decided after login, on the authenticated connection (me.needsSetup),
  // because an anonymous read may be denied by the directory's ACLs.
  async function boot() {
    app.loading = true
    try {
      const status = await api.get('/setup/status')
      app.reachable = status.reachable
      app.adminUid = status.adminUid || 'admin'
      app.adminDn = status.adminDn || ''
      app.version = status.version || ''
      if (status.reachable) {
        await loadSession()
      }
    } catch (e) {
      app.reachable = false
    } finally {
      app.loading = false
    }
  }

  async function loadSession() {
    try {
      const me = await api.get('/me')
      setCsrf(me.csrf)
      app.me = me
      app.meta = await api.get('/meta')
      // Auto-logout: on session expiry (idle timeout or a 401), switch to login.
      configureSession(app.meta.sessionTimeoutSeconds, () => {
        setCsrf('')
        app.me = null
      })
    } catch (e) {
      app.me = null // not logged in
    }
  }

  onMount(() => {
    if (!activating) boot()
  })
</script>

{#if activating}
  <Activate />
{:else if app.loading}
  <div class="center-page"><p class="muted">{t('Lädt …')}</p></div>
{:else if !app.reachable}
  <div class="center-page">
    <div class="panel card">
      <h1>{t('Verbindung fehlgeschlagen')}</h1>
      <p class="muted">{t('Der LDAP-Server ist nicht erreichbar. Bitte Konfiguration und Server prüfen.')}</p>
      <button onclick={boot}>{t('Erneut versuchen')}</button>
    </div>
  </div>
{:else if !app.me}
  <Login onLogin={loadSession} />
{:else if app.me.needsSetup}
  <Setup onDone={loadSession} />
{:else if app.me.isAdmin}
  <AdminApp />
{:else}
  <SelfService />
{/if}
