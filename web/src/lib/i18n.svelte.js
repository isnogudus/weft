// Lightweight i18n. The German source strings are the keys; only English needs
// a dictionary. t() returns the German key verbatim for `de`, the mapped
// English string for `en` (falling back to the key if unmapped). Placeholders
// look like {name} and are filled from the params object.
//
// The locale is a $state object named `i18n` (NOT `state`, to avoid shadowing
// the $state rune) and is persisted to localStorage.

const STORAGE_KEY = 'weft.lang'

function detect() {
  try {
    const saved = localStorage.getItem(STORAGE_KEY)
    if (saved === 'de' || saved === 'en') return saved
  } catch {}
  const nav = (typeof navigator !== 'undefined' && navigator.language) || 'de'
  return nav.toLowerCase().startsWith('en') ? 'en' : 'de'
}

export const i18n = $state({ lang: detect() })

export function setLang(lang) {
  i18n.lang = lang
  try {
    localStorage.setItem(STORAGE_KEY, lang)
  } catch {}
}

const en = {
  // App / generic
  'Lädt …': 'Loading …',
  'Verbindung fehlgeschlagen': 'Connection failed',
  'Der LDAP-Server ist nicht erreichbar. Bitte Konfiguration und Server prüfen.':
    'The LDAP server is unreachable. Please check the configuration and the server.',
  'Erneut versuchen': 'Retry',
  'Abbrechen': 'Cancel',
  'Schließen': 'Close',
  'Löschen': 'Delete',
  'Entfernen': 'Remove',
  'Hinzufügen': 'Add',
  'Anlegen': 'Create',
  'Speichern': 'Save',
  'Fehlgeschlagen.': 'Failed.',

  // Login
  'LDAP-Benutzerverwaltung': 'LDAP user management',
  'Benutzername (uid)': 'Username (uid)',
  'Passwort': 'Password',
  'Zu viele Versuche. Bitte später erneut.': 'Too many attempts. Please try again later.',
  'Anmeldung fehlgeschlagen.': 'Login failed.',
  'Anmelden …': 'Signing in …',
  'Anmelden': 'Sign in',
  'Abmelden': 'Sign out',

  // Setup
  'Ersteinrichtung': 'Initial setup',
  'Das Verzeichnis enthält die Grundstruktur noch nicht. Sie wird jetzt einmalig angelegt:':
    'The directory does not contain the base structure yet. It will be created once, now:',
  'Wird eingerichtet …': 'Setting up …',
  'Einrichten': 'Set up',
  'Einrichtung fehlgeschlagen.': 'Setup failed.',
  'Angemeldet als': 'Signed in as',
  'bindet als': 'binds as',
  'Vorhandene Einträge bleiben unverändert.': 'Existing entries are left untouched.',

  // AdminApp
  'Mein Passwort': 'My password',
  'Benutzer': 'Users',
  'Gruppen': 'Groups',

  // Change / reset password
  'Eigenes Passwort ändern': 'Change my password',
  'Aktuelles Passwort': 'Current password',
  'Neues Passwort': 'New password',
  'Neues Passwort bestätigen': 'Confirm new password',
  'Bestätigen': 'Confirm',
  'Passwörter stimmen nicht überein.': 'Passwords do not match.',
  'Höchstens {n} Zeichen.': 'At most {n} characters.',
  'Aktuelles Passwort ist falsch.': 'Current password is incorrect.',
  'Passwort geändert.': 'Password changed.',
  'Passwort gesetzt.': 'Password set.',
  'Ändern': 'Change',
  'Passwort ändern': 'Change password',
  'Passwort zurücksetzen: {uid}': 'Reset password: {uid}',
  'Setzen': 'Set',

  // Users list
  'Suche (uid, Name) …': 'Search (uid, name) …',
  'Neuer Benutzer': 'New user',
  'Bearbeiten': 'Edit',
  'Details anzeigen': 'Show details',
  'Benutzer: {uid}': 'User: {uid}',
  'Vorname': 'First name',
  'Keine Benutzer.': 'No users.',
  'Name': 'Name',
  'Mail': 'Mail',
  'Benutzer "{uid}" wirklich löschen?': 'Really delete user "{uid}"?',

  // User editor
  'Benutzer {uid} bearbeiten': 'Edit user {uid}',
  'Vorname (givenName)': 'First name (givenName)',
  'Nachname (sn) *': 'Surname (sn) *',
  'Anzeigename (cn) *': 'Display name (cn) *',
  'Passwort *': 'Password *',
  'POSIX-Profil (Shell-Account)': 'POSIX profile (shell account)',
  'uidNumber (leer = automatisch)': 'uidNumber (empty = automatic)',
  'Primärgruppe (gidNumber)': 'Primary group (gidNumber)',
  'Mail-Profil': 'Mail profile',
  'Weitere Attribute': 'Additional attributes',
  'Primäradresse ({attr})': 'Primary address ({attr})',
  'Aliase (eine pro Zeile)': 'Aliases (one per line)',
  'Passwort: höchstens {n} Zeichen.': 'Password: at most {n} characters.',
  'Speichern fehlgeschlagen.': 'Saving failed.',

  // User groups modal
  'Gruppen von {uid}': 'Groups of {uid}',
  'Keine Gruppenzugehörigkeiten.': 'No group memberships.',
  'Gruppe': 'Group',
  'Art': 'Type',
  'Primär': 'Primary',
  'Supplementär': 'Supplementary',

  // Groups
  'Neue Gruppe (cn)': 'New group (cn)',
  'Keine Gruppen.': 'No groups.',
  'Mitglieder': 'Members',
  'Gruppe "{cn}" wirklich löschen?': 'Really delete group "{cn}"?',

  // Group members modal
  'Mitglieder: {cn}': 'Members: {cn}',
  'Supplementäre Mitglieder (memberUid). Die Primärgruppe wird über die gidNumber am Benutzer gesetzt und erscheint hier nicht.':
    'Supplementary members (memberUid). The primary group is set via the user\'s gidNumber and does not appear here.',
  'uid hinzufügen': 'add uid',
  'Keine Mitglieder.': 'No members.',

  // Self-service
  'Mein Profil': 'My profile',
  'Name (cn)': 'Name (cn)',
  'Nachname (sn)': 'Surname (sn)',
  'Anzeigename': 'Display name',
  'Mail-Aliase': 'Mail aliases',
  'Meine Gruppen': 'My groups',
  'Keine.': 'None.',

  // Passwords / generator
  'Vorschlagen': 'Suggest',
  'Passwort vorschlagen': 'Suggest a password',
  'Bitte ein Passwort eingeben oder eines vorschlagen lassen.': 'Please enter a password, or have one suggested.',

  // Activation links (admin side)
  'Zugang': 'Access',
  'Aktivierungslink': 'Activation link',
  'Neuer Aktivierungslink': 'New activation link',
  'Aktualisieren': 'Refresh',
  'Aktivierungslink erzeugen': 'Create activation link',
  'Neuen Link erzeugen': 'Create a new link',
  'Alle Benutzer sind aktiviert.': 'All users are activated.',
  'Nicht aktiviert': 'Not activated',
  'Link abgelaufen': 'Link expired',
  'Link gültig bis {date}': 'Link valid until {date}',
  'Link abgelaufen am {date}': 'Link expired on {date}',
  'Aktivierung': 'Activation',
  'Nicht aktiviert, Link gültig bis {date}': 'Not activated, link valid until {date}',
  'Nicht aktiviert, Link abgelaufen am {date}': 'Not activated, link expired on {date}',
  'Mit diesem Konto kann sich niemand anmelden. Neuen Link erzeugen, ein Passwort setzen oder den Benutzer löschen.':
    'Nobody can log in to this account. Create a new link, set a password or delete the user.',
  'Nicht erfasst. Ob ein Aktivierungslink noch offen ist, zeigt weft nur, wenn in weft.conf „marker attribute“ gesetzt ist.':
    'Not recorded. weft shows whether an activation link is still outstanding only if "marker attribute" is set in weft.conf.',
  'Offene Aktivierungslinks werden nicht angezeigt, weil in weft.conf „marker attribute“ nicht gesetzt ist.':
    'Outstanding activation links are not shown, because "marker attribute" is not set in weft.conf.',
  'Aktiviert am {date}': 'Activated on {date}',
  'Anzeigen:': 'Show:',
  'Alle': 'All',
  'Nicht aktiviert ({n})': 'Not activated ({n})',
  'Link abgelaufen ({n})': 'Link expired ({n})',
  'Gesperrt ({n})': 'Locked ({n})',
  'Link gültig bis': 'Link valid until',
  'Abgelaufene Links bearbeiten …': 'Handle expired links …',
  'Aktivierung nicht möglich': 'Activation not possible',
  'Dieser Link ist unvollständig.': 'This link is incomplete.',
  'Bitte den Link vollständig aus der Nachricht kopieren und erneut öffnen.':
    'Please copy the complete link from the message and open it again.',
  'Wenn Sie Ihr Konto schon aktiviert haben, melden Sie sich mit Ihrem Passwort an. Andernfalls fordern Sie bitte bei der Administration einen neuen Link an.':
    'If you have already activated your account, log in with your password. Otherwise please ask the administration for a new link.',
  // Expired activation links
  'Neue Links ausstellen oder die Konten löschen': 'Issue new links or delete the accounts',
  'Abgelaufene Aktivierungslinks': 'Expired activation links',
  'Keine abgelaufenen Links.': 'No expired links.',
  'Diese Konten wurden nie aktiviert, und ihr Link ist abgelaufen. Anmelden kann sich damit niemand. Ein neuer Link gibt dem Benutzer eine weitere Frist; Löschen entfernt das Konto.':
    'These accounts were never activated, and their link has expired. Nobody can log in to them. A new link gives the user another period; deleting removes the account.',
  'Alle auswählen': 'Select all',
  'Abgelaufen am': 'Expired on',
  'Gesperrte Konten ({n}) bleiben hier unberührt: Ein neuer Link würde sie entsperren. Sie lassen sich einzeln über die Benutzerliste bearbeiten.':
    'Locked accounts ({n}) are left alone here: a new link would unlock them. They can be handled one by one from the user list.',
  '{done} von {total} …': '{done} of {total} …',
  'Löschen ({n})': 'Delete ({n})',
  'Neue Links ausstellen ({n})': 'Issue new links ({n})',
  '{n} Benutzer wirklich löschen? Das lässt sich nicht rückgängig machen.':
    'Really delete {n} users? This cannot be undone.',
  '{n} neue Links ausgestellt.': '{n} new links issued.',
  '{n} Benutzer gelöscht.': '{n} users deleted.',
  '{n} fehlgeschlagen:': '{n} failed:',
  '{n} nicht mehr bearbeitet, weil die Sitzung abgelaufen ist.':
    '{n} not processed, because the session has expired.',
  // Account lock
  'Sperren': 'Lock',
  'Entsperren': 'Unlock',
  'Gesperrt': 'Locked',
  'Status': 'Status',
  'Keine gesperrten Benutzer.': 'No locked users.',
  'Anmelden ist nicht möglich, das Passwort bleibt erhalten.': 'Logging in is not possible; the password is kept.',
  'Konto "{uid}" sperren? Anmelden ist dann nicht mehr möglich, weder hier noch bei Anwendungen, die das Verzeichnis nutzen. Das Passwort bleibt erhalten und gilt nach dem Entsperren wieder.':
    'Lock account "{uid}"? Logging in is then no longer possible, neither here nor in applications that use the directory. The password is kept and works again after unlocking.',
  'Konto "{uid}" entsperren? Das Passwort von vor der Sperre gilt dann wieder.':
    'Unlock account "{uid}"? The password from before the lock works again then.',
  'Anmelden ist nicht möglich. Entsperren macht das Passwort von vor der Sperre wieder gültig; ein neues Passwort oder ein neuer Link hebt die Sperre ebenfalls auf.':
    'Logging in is not possible. Unlocking makes the password from before the lock valid again; a new password or a new link lifts the lock as well.',
  'Das Konto wird dabei entsperrt.': 'This unlocks the account.',
  'Das Konto ist gesperrt. Ein neues Passwort entsperrt es.': 'The account is locked. A new password unlocks it.',
  'Umbenennen': 'Rename',
  'Benutzer {uid} umbenennen': 'Rename user {uid}',
  'Neuer Name ({attr})': 'New name ({attr})',
  '{old} heißt jetzt {new}': '{old} is now called {new}',
  'Vorsicht: Für Anwendungen, die das Verzeichnis nutzen, ist das meist ein neues Konto, und das alte ist gelöscht. Was dort am alten Namen hängt (Postfach, Dateien, Berechtigungen), wandert nicht mit.':
    'Careful: to applications that use the directory this is usually a new account, and the old one is deleted. What is tied to the old name there (mailbox, files, permissions) does not move along.',
  'Im Verzeichnis selbst bleiben Passwort und Gruppen erhalten. Der Benutzer meldet sich danach mit dem neuen Namen an.':
    'In the directory itself, password and groups are kept. The user logs in with the new name from then on.',
  'Ich habe geprüft, was am alten Namen hängt.': 'I have checked what is tied to the old name.',
  'homeDirectory bleibt {dir} und lässt sich unter „Bearbeiten“ anpassen.':
    'homeDirectory stays {dir} and can be changed under "Edit".',
  'Der offene Aktivierungslink wird ungültig. Nach dem Umbenennen wird ein neuer angezeigt.':
    'The outstanding activation link becomes invalid. A new one is shown after the rename.',
  'Ein noch nicht eingelöster Aktivierungslink wird ungültig. Danach bei Bedarf in den Benutzerdetails einen neuen erzeugen.':
    'An activation link not redeemed yet becomes invalid. Create a new one in the user details afterwards if needed.',
  'Der bisherige Aktivierungslink ist mit dem alten Namen ungültig geworden. Hier ist der neue.':
    'The previous activation link became invalid with the old name. Here is the new one.',
  'Der bisherige Aktivierungslink ist ungültig geworden, und ein neuer konnte nicht erzeugt werden. Bitte in den Benutzerdetails einen neuen Link erzeugen.':
    'The previous activation link became invalid, and a new one could not be issued. Please create a new link in the user details.',
  'Passwort festlegen': 'Set a password',
  'Der Benutzer bekommt kein Passwort. Nach dem Anlegen wird ein Link angezeigt, über den er sich selbst eines erzeugt.':
    'The user gets no password. After creation a link is shown through which they generate one themselves.',
  'Benutzer {uid} angelegt': 'User {uid} created',
  'Aktivierungslink für {uid}:': 'Activation link for {uid}:',
  'Kopieren': 'Copy',
  'Kopiert': 'Copied',
  'Kopieren fehlgeschlagen. Bitte den Link markieren und von Hand kopieren.':
    'Copying failed. Please select the link and copy it by hand.',
  'Gültig bis {date}.': 'Valid until {date}.',
  'Wer den Link öffnet, bekommt einmalig ein neues Passwort angezeigt; danach ist der Link verbraucht. Anmelden kann man sich mit dem Link selbst nicht.':
    'Whoever opens the link is shown a new password once; after that the link is used up. The link itself cannot be used to log in.',
  'Der Link wird nur jetzt angezeigt. Geht er verloren, lässt sich in den Benutzerdetails ein neuer erzeugen.':
    'The link is shown only now. If it gets lost, a new one can be created in the user details.',
  'Neuen Aktivierungslink für "{uid}" erzeugen? Das bisherige Passwort und ein früherer Link werden sofort ungültig.':
    'Create a new activation link for "{uid}"? The current password and any earlier link stop working immediately.',

  // Activation page (user side)
  'Konto aktivieren': 'Activate account',
  'Konto {uid} aktivieren': 'Activate account {uid}',
  'Konto {uid} ist aktiviert': 'Account {uid} is activated',
  'Mit der Aktivierung wird ein Passwort für Sie erzeugt und einmalig angezeigt. Der Link ist danach verbraucht.':
    'Activating generates a password for you and shows it once. The link is used up afterwards.',
  'Aktiviere …': 'Activating …',
  'Ihr Passwort:': 'Your password:',
  'Die Punkte gehören zum Passwort.': 'The dots are part of the password.',
  'Passwort kopieren': 'Copy password',
  'Kopieren fehlgeschlagen. Bitte das Passwort abschreiben.': 'Copying failed. Please write the password down.',
  'Das Passwort wird nicht noch einmal angezeigt. Bitte jetzt notieren oder im Passwortmanager speichern.':
    'The password will not be shown again. Please note it down or save it in your password manager now.',
  'Nach der Anmeldung können Sie es unter „Passwort ändern“ durch ein eigenes ersetzen.':
    'After signing in you can replace it with one of your own under “Change password”.',
  'Weiter zur Anmeldung': 'Continue to sign in',
  'Zur Anmeldung': 'Go to sign in',
  'Dieser Link ist ungültig oder wurde bereits verwendet.': 'This link is invalid or has already been used.',
  'Dieser Link ist abgelaufen.': 'This link has expired.',
  'Aktivierungslinks sind auf diesem Server nicht eingerichtet.': 'Activation links are not set up on this server.',
  'Bitte bei der Administration einen neuen Link anfordern.': 'Please ask your administrator for a new link.',
  'Aktivierung derzeit nicht möglich': 'Activation not possible at the moment',
  'Das Verzeichnis hat das Setzen Ihres Passworts abgelehnt.': 'The directory refused to set your password.',
  'Ihr Link ist in Ordnung und bleibt gültig. Bitte geben Sie der Administration Bescheid: Dem Konto fehlt im Verzeichnis das Recht, das eigene Passwort zu setzen. Versuchen Sie es danach erneut.': 'Your link is fine and stays valid. Please tell your administrator: in the directory the account lacks the right to set its own password. Then try again.',
  'Erneut versuchen': 'Try again',

  // Bulk import
  'Importieren': 'Import',
  'Benutzer importieren': 'Import users',
  'CSV-, Excel- (.xlsx) oder Numbers-Datei wählen. Die Datei wird im Browser gelesen; erst der Import überträgt Daten.':
    'Choose a CSV, Excel (.xlsx) or Numbers file. It is parsed in your browser; nothing is transferred until you start the import.',
  'Die Datei enthält keine Zeilen.': 'The file contains no rows.',
  'Datei konnte nicht gelesen werden.': 'Could not read the file.',
  '{n} Zeilen': '{n} rows',
  'Kopfzeile (Zeile Nr.)': 'Header row (line no.)',
  'POSIX-Profil anlegen': 'Create POSIX profile',
  'Primärgruppe': 'Primary group',
  '— ignorieren —': '— ignore —',
  'Zurück': 'Back',
  'Weiter zur Überprüfung': 'Continue to review',
  'Keine Spalte ist "uid" zugeordnet (oder alternativ Vor- und Nachname).':
    'No column is mapped to "uid" (or, alternatively, first and last name).',
  '{n} uids wurden aus Vorname.Nachname abgeleitet.':
    '{n} uids were derived from firstname.lastname.',
  '{n} davon mit Zahlensuffix wegen Namenskollision — bitte prüfen (gelb markiert).':
    '{n} of them got a numeric suffix due to a name collision — please review (highlighted in yellow).',
  'Automatisch mit Zahlensuffix versehen: Es gibt schon einen Benutzer dieses Namens mit anderer Mail-Adresse.':
    'Automatically suffixed: a user of this name already exists with a different mail address.',
  'Entscheidet über die Namenskollision: {uid} hat die Mail {mail}. Dieselbe Mail eintragen, wenn es dieselbe Person ist — die Zeile wird dann übersprungen.':
    'Decides the name collision: {uid} has the mail {mail}. Enter the same mail if this is the same person — the row will then be skipped.',
  'Namenskollision — bitte prüfen': 'Name collision — please review',
  'Verzeichnis:': 'Directory:',
  'Im Verzeichnis vorhandener Benutzer': 'User already present in the directory',
  'existiert mit anderer Mail — andere Person? Dann uid ändern':
    'exists with a different mail — another person? Then change the uid',
  'weicht von der Mail im Verzeichnis ab': 'differs from the mail in the directory',
  'ohne Mail': 'no mail',
  '{n} Zeilen; {ok} bereit, {conflict} übersprungen (uid existiert), {invalid} fehlerhaft.':
    '{n} rows; {ok} ready, {conflict} skipped (uid exists), {invalid} invalid.',
  'Zeilen ohne Passwort bekommen einen Aktivierungslink; alle Felder sind editierbar.':
    'Rows without a password get an activation link; every field is editable.',
  'Für Zeilen ohne Passwort wird beim Import eines erzeugt; alle Felder sind editierbar.':
    'Rows without a password get a generated one during the import; every field is editable.',
  'wird erzeugt': 'will be generated',
  'Status': 'Status',
  'Prüfe gegen das Verzeichnis …': 'Checking against the directory …',
  'Importiere … {done}/{total}': 'Importing … {done}/{total}',
  'Import starten ({n} Benutzer)': 'Start import ({n} users)',
  '„Import starten“ setzt beim fehlgeschlagenen Block fort.': '“Start import” resumes at the failed chunk.',
  '{created} angelegt, {skipped} übersprungen (bereits vorhanden), {failed} fehlgeschlagen.':
    '{created} created, {skipped} skipped (already present), {failed} failed.',
  'Die Aktivierungslinks sind NUR JETZT abrufbar und werden nirgends gespeichert.':
    'The activation links are available ONLY NOW and are not stored anywhere.',
  'Aktivierungslinks als CSV herunterladen ({n})': 'Download activation links as CSV ({n})',
  'Jeder Link zeigt beim Öffnen einmalig ein neues Passwort an und ist danach verbraucht. Anmelden kann man sich mit einem Link nicht.':
    'Each link shows a new password once when opened and is used up afterwards. A link cannot be used to log in.',
  'Die Passwörter sind NUR JETZT abrufbar und werden nirgends gespeichert.':
    'The passwords are available ONLY NOW and are not stored anywhere.',
  'Passwörter als CSV herunterladen ({n})': 'Download passwords as CSV ({n})',
  '{n} Benutzer wurden angelegt, aber die Antwort mit ihrem Aktivierungslink ging verloren. Bitte in den Benutzerdetails einen neuen Link erzeugen:':
    '{n} users were created, but the answer carrying their activation link was lost. Please create a new link in the user details:',
  '{n} Benutzer wurden angelegt, aber die Antwort mit ihrem Passwort ging verloren. Bitte das Passwort neu setzen:':
    '{n} users were created, but the answer carrying their password was lost. Please reset the password:',
  'Fehlgeschlagene Zeilen können nach Korrektur erneut importiert werden.':
    'Failed rows can be corrected and imported again.',
  'Zurück zur Überprüfung': 'Back to review',
  'angelegt': 'created',
  'existiert': 'exists',
  'unbekannt (Verbindung unterbrochen)': 'unknown (connection lost)',
  'übersprungen': 'skipped',
  'Fehler': 'error',
  'fehlerhaft': 'invalid',
  'Server': 'server',
  // Row validation reasons (from importModel.js validateRow)
  'uid fehlt': 'uid missing',
  'ungültige uid': 'invalid uid',
  'uid doppelt in der Datei': 'duplicate uid in the file',
  'uid existiert bereits': 'uid already exists',
  'Nachname (sn) fehlt': 'surname (sn) missing',
  'cn fehlt': 'cn missing',
  'Steuerzeichen im Wert': 'control characters in value',
  'ungültige Adresse': 'invalid address',
  'Adresse doppelt in der Datei': 'duplicate address in the file',
  'Adresse doppelt in der Datei — vermutlich doppelte Zeile': 'duplicate address in the file — probably a duplicated row',
  'Adresse bereits im Verzeichnis': 'address already in the directory',
  'keine Zahl': 'not a number',
  'doppelt in der Datei': 'duplicate in the file',
  'bereits vergeben': 'already taken',
  'Pflichtfeld': 'required',
  'ungültiger Wert': 'invalid value',
  'Aktueller Wert (nicht in der Liste): {v}': 'Current value (not in the list): {v}',

  // Pagination (Users list)
  'Weiter': 'Next',
  'pro Seite': 'per page',
  '{total} Benutzer, Seite {page} von {totalPages}': '{total} users, page {page} of {totalPages}',
  'Insgesamt {n} Benutzer': '{n} users in total',

  // Test-user generator (bulk import wizard)
  'Datei hochladen': 'Upload a file',
  'Testbenutzer generieren': 'Generate test users',
  'Erzeugt eine Reihe synthetischer Testbenutzer (z. B. anna_m000, anna_m001, …) mit zufälligen Werten für die konfigurierten Zusatzattribute — nur für Tests/Demos.':
    'Creates a batch of synthetic test users (e.g. anna_m000, anna_m001, …) with randomised values for the configured extra attributes — for tests/demos only.',
  'Start': 'Start',
  'Anzahl': 'Count',
  'Mail-Domain (optional)': 'Mail domain (optional)',
  'Generieren und prüfen': 'Generate and review',
  'Vor- und Nachname für die Testbenutzer sind erforderlich.': 'First and last name are required for the test users.',
  'Anzahl muss zwischen 1 und 500 liegen.': 'Count must be between 1 and 500.',
  'Einheitliches Passwort für alle Testbenutzer verwenden': 'Use one password for all test users',
  'Bitte ein einheitliches Passwort eingeben oder eines vorschlagen lassen.': 'Please enter a shared password, or generate a suggestion.',

  // Test data for a single new user
  'Testdaten einfüllen': 'Fill in test data',
  'Füllt leere Felder: {id} und Anzeigename aus Vor- und Nachname, Zufallswerte für die weiteren Attribute.':
    'Fills empty fields: {id} and display name from first and last name, random values for the further attributes.',
  'Für {id} und Anzeigename zuerst Vor- und Nachname eintragen, dann noch einmal einfüllen.':
    'For {id} and display name, enter first and last name first, then fill in again.',
  'Füllt leere Felder: {id}, Anzeigename und Mail-Adresse aus Vor- und Nachname, Zufallswerte für die weiteren Attribute.':
    'Fills empty fields: {id}, display name and mail address from first and last name, random values for the further attributes.',
  'Für {id}, Anzeigename und Mail-Adresse zuerst Vor- und Nachname eintragen, dann noch einmal einfüllen.':
    'For {id}, display name and mail address, enter first and last name first, then fill in again.',
  'Ohne Mail-Domain bekommt jeder Testbenutzer eine Adresse in der Testdomain seines Bundeslands, z. B. bayern.{domain}.':
    'Without a mail domain every test user gets an address in the test domain of their state, e.g. bayern.{domain}.',
}

const tables = { de: {}, en }

// The API answers in English. Its fixed error messages (writeError in
// internal/server) are mapped back to German here so the German UI stays
// German; messages with dynamic parts (e.g. validation details from the
// service layer) pass through unchanged.
const serverDe = {
  'invalid request': 'ungültige Anfrage',
  'no rows': 'keine Zeilen',
  'too many rows per request (max. 100)': 'zu viele Zeilen pro Anfrage (max. 100)',
  'too many lookup keys per request (max. 2000)': 'zu viele Suchwerte pro Anfrage (max. 2000)',
  'duplicate uid in the file': 'doppelte uid in der Datei',
  'not found': 'nicht gefunden',
  'already exists': 'existiert bereits',
  'permission denied': 'keine Berechtigung',
  'invalid credentials': 'ungültige Anmeldedaten',
  'uid/gid range exhausted': 'uid/gid-Bereich erschöpft',
  'directory error': 'Verzeichnisfehler',
  'not logged in': 'nicht angemeldet',
  'session expired': 'Sitzung abgelaufen',
  'invalid CSRF token': 'ungültiges CSRF-Token',
  'administrators only': 'nur für Administratoren',
  'too many attempts, please try again later': 'zu viele Versuche, bitte später erneut',
  'username and password required': 'Benutzername und Passwort erforderlich',
  'admin login is disabled': 'Admin-Anmeldung ist deaktiviert',
  'could not create session': 'Sitzung konnte nicht erstellt werden',
  "the admin password is the directory server's rootpw and is changed in its configuration (ldapd.conf rootpw / olcRootPW)":
    'das Admin-Passwort ist das rootpw des Verzeichnisservers und wird in dessen Konfiguration geändert (ldapd.conf rootpw / olcRootPW)',
  'password written but not confirmed (directory error) -- log in again to check which password is in effect':
    'Passwort geschrieben, aber nicht bestätigt (Verzeichnisfehler) – bitte neu anmelden, um zu prüfen, welches Passwort gilt',
  'the admin password cannot be changed in weft (no admin password change)':
    'das Admin-Passwort kann in weft nicht geändert werden (no admin password change)',
  'new password required': 'neues Passwort erforderlich',
  'invalid uid': 'ungültige uid',
  'uid required': 'uid erforderlich',
  'current password is incorrect': 'aktuelles Passwort ist falsch',
  'activation link is invalid or has already been used': 'Aktivierungslink ist ungültig oder wurde bereits verwendet',
  'activation link has expired': 'Aktivierungslink ist abgelaufen',
  'the directory did not allow this account to set its password': 'Das Verzeichnis hat diesem Konto nicht erlaubt, sein Passwort zu setzen',
  'activation links are not enabled on this server': 'Aktivierungslinks sind auf diesem Server nicht eingerichtet',
  'the admin account cannot be renamed or locked': 'das Admin-Konto kann nicht umbenannt oder gesperrt werden',
  'the admin uid cannot be given to another user': 'die Admin-uid kann keinem anderen Benutzer gegeben werden',
  'this account has no password, so there is nothing to lock': 'dieses Konto hat kein Passwort, es gibt also nichts zu sperren',
  'the password of this account is stored in a format weft cannot lock':
    'das Passwort dieses Kontos ist in einem Format gespeichert, das weft nicht sperren kann',
}

// serverMsg localizes an error message received from the API.
export function serverMsg(msg) {
  return (i18n.lang === 'de' && serverDe[msg]) || msg
}

export function t(key, params) {
  let s = (tables[i18n.lang] && tables[i18n.lang][key]) || key
  if (params) {
    for (const k of Object.keys(params)) {
      s = s.replaceAll('{' + k + '}', params[k])
    }
  }
  return s
}
