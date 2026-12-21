// How a configured extra attribute (meta.userAttrs) is shown read-only, in
// the user details and in a user's own profile.

// extraDisplay returns the text to show for attribute a of an entry whose
// extra attributes are `extra`, or '' if there is nothing to show.
//  - An entry without the attribute is shown as the attribute's default.
//  - For an attribute with options the option's label is shown instead of
//    the raw LDAP value; a value that is not among the options (set before
//    the options existed, or by another tool) is shown as it is.
export function extraDisplay(a, extra, lang) {
  const v = extra?.[a.attr] || a.default || ''
  if (!v) return ''
  const o = (a.options || []).find((o) => o.value === v)
  if (!o) return v
  return (lang === 'de' ? o.labelDe : o.labelEn) || o.value
}
