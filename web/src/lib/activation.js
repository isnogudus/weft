// Activation links. The server issues only a token (and its expiry); the link
// is built here, because only the browser knows the address weft is reached
// under. uid and token travel in the URL fragment: browsers do not send it, so
// the token ends up in no access log, no proxy log and no referer. The
// activation page reads it back from location.hash and posts it.

export const ACTIVATE_PATH = '/activate'

// activationLink builds the link for a freshly issued token.
export function activationLink(origin, uid, token) {
  const frag = new URLSearchParams({ uid, token })
  return `${origin}${ACTIVATE_PATH}#${frag}`
}

// parseActivationFragment reads uid and token back from location.hash. Missing
// parts come back as empty strings; the server decides what is valid.
export function parseActivationFragment(hash) {
  const frag = new URLSearchParams((hash || '').replace(/^#/, ''))
  return { uid: frag.get('uid') || '', token: frag.get('token') || '' }
}

// The shape of a token: expiry in Unix seconds, a dot, 32 letters and digits.
// Must stay in step with parseActivationToken in
// internal/service/activation.go.
const TOKEN_PATTERN = /^\d{1,12}\.[A-Za-z0-9]{32}$/

// isCompleteToken reports whether a token has the full shape. A link that lost
// characters on its way (cut off when copied, wrapped by a mail client) fails
// here, so the page can say "copy it again" instead of sending it and getting
// the server's "invalid or already used" -- which would tell the user to ask
// for a new link although theirs still works. The shape is not a secret, and
// the server remains the judge of whether a well-formed token is valid.
export function isCompleteToken(token) {
  return TOKEN_PATTERN.test(token || '')
}

// isActivationPath reports whether the SPA was opened through an activation
// link (with or without a trailing slash).
export function isActivationPath(pathname) {
  return (pathname || '').replace(/\/+$/, '') === ACTIVATE_PATH
}

// formatExpiry renders the server's RFC 3339 expiry in the reader's locale and
// time zone.
export function formatExpiry(expires, lang) {
  const d = new Date(expires)
  if (Number.isNaN(d.getTime())) return ''
  return d.toLocaleString(lang === 'de' ? 'de-DE' : 'en-GB', { dateStyle: 'medium', timeStyle: 'short' })
}

// copyText puts text on the clipboard and reports whether that worked. The
// Clipboard API needs a secure context (HTTPS or localhost); on plain HTTP the
// old execCommand path still does the job.
export async function copyText(text) {
  try {
    if (navigator.clipboard && window.isSecureContext) {
      await navigator.clipboard.writeText(text)
      return true
    }
  } catch {
    // fall through to the legacy path
  }
  try {
    const ta = document.createElement('textarea')
    ta.value = text
    ta.setAttribute('readonly', '')
    ta.style.position = 'fixed'
    ta.style.opacity = '0'
    document.body.appendChild(ta)
    ta.select()
    const ok = document.execCommand('copy')
    ta.remove()
    return ok
  } catch {
    return false
  }
}
