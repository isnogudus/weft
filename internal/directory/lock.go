package directory

import "strings"

// Locking an account keeps its password and makes it unusable: weft puts a
// "!" between the scheme and the hash of each userPassword value, the way
// passwd -l does in a shadow file.
//
//	{CRYPT}$2b$12$...   ->   {CRYPT}!$2b$12$...
//
// The server still recognises the scheme, tries to verify against what follows
// and fails for every password: crypt(3) output never starts with "!" and the
// comparison includes it, and "!" is no base64 character, so decoding a digest
// fails. Unlocking removes the "!" again, and with that the password from
// before the lock binds as it did.
//
// A value is only locked in a scheme the server verifies as a hash. ldapd
// compares everything it does not recognise as cleartext, so a value in a
// scheme unknown to it -- locked or not -- would be a password in itself.

// lockMark is what a locked value carries right after its scheme.
const lockMark = "!"

// LockSchemes is the set of userPassword schemes (upper case, without braces)
// a server verifies as a hash, and which weft therefore locks. Values in any
// other scheme -- {SASL} and {KERBEROS} name an identity rather than hold a
// hash, a value without a scheme is cleartext -- are refused instead of
// guessed at.
type LockSchemes map[string]bool

var (
	// LdapdLockSchemes are the hash schemes of OpenBSD ldapd (auth.c). Its
	// {BSDAUTH} hands the check to another system and is left out.
	LdapdLockSchemes = LockSchemes{"CRYPT": true, "SHA": true, "SSHA": true}
	// OpenLDAPLockSchemes are slapd's built-in hash schemes plus those of its
	// sha2 and argon2 password modules.
	OpenLDAPLockSchemes = LockSchemes{
		"CRYPT": true, "ARGON2": true,
		"MD5": true, "SMD5": true, "SHA": true, "SSHA": true,
		"SHA256": true, "SSHA256": true, "SHA384": true, "SSHA384": true,
		"SHA512": true, "SSHA512": true,
	}
)

// splitScheme takes "{SCHEME}rest" apart. ok is false for a value without a
// scheme prefix.
func splitScheme(v string) (scheme, rest string, ok bool) {
	if !strings.HasPrefix(v, "{") {
		return "", "", false
	}
	end := strings.IndexByte(v, '}')
	if end < 2 {
		return "", "", false
	}
	return v[1:end], v[end+1:], true
}

// passwordValueLocked reports whether one userPassword value is locked.
func passwordValueLocked(v string) bool {
	_, rest, ok := splitScheme(v)
	return ok && strings.HasPrefix(rest, lockMark)
}

// PasswordLocked reports whether an entry with these userPassword values is
// locked: it has a password, and no value of it can bind. An entry without a
// password is not locked -- there is nothing an unlock could bring back.
func PasswordLocked(values []string) bool {
	if len(values) == 0 {
		return false
	}
	for _, v := range values {
		if !passwordValueLocked(v) {
			return false
		}
	}
	return true
}

// LockPassword returns the userPassword values of a locked entry. Values
// locked already are kept as they are. It fails with ErrNoPassword if there is
// nothing to lock and with ErrPasswordFormat if a value is in none of the
// given schemes; the entry must then stay untouched, since locking only some
// values would leave it open.
func LockPassword(values []string, schemes LockSchemes) ([]string, error) {
	if len(values) == 0 {
		return nil, ErrNoPassword
	}
	out := make([]string, len(values))
	for i, v := range values {
		scheme, rest, ok := splitScheme(v)
		if !ok || !schemes[strings.ToUpper(scheme)] {
			return nil, ErrPasswordFormat
		}
		if strings.HasPrefix(rest, lockMark) {
			out[i] = v
			continue
		}
		out[i] = "{" + scheme + "}" + lockMark + rest
	}
	return out, nil
}

// UnlockPassword returns the userPassword values with the lock removed. Values
// that are not locked are kept as they are.
func UnlockPassword(values []string) []string {
	out := make([]string, len(values))
	for i, v := range values {
		scheme, rest, ok := splitScheme(v)
		if !ok || !strings.HasPrefix(rest, lockMark) {
			out[i] = v
			continue
		}
		out[i] = "{" + scheme + "}" + strings.TrimPrefix(rest, lockMark)
	}
	return out
}
