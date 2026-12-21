import { describe, expect, it } from 'vitest'
import { extraDisplay } from './userAttrs.js'

const visibility = {
  attr: 'destinationIndicator',
  default: 'ShowEverywhere',
  options: [
    { value: 'ShowEverywhere', labelDe: 'Überall sichtbar', labelEn: 'Visible everywhere' },
    { value: 'HideExternally', labelDe: 'Nur lokal', labelEn: '' },
  ],
}

describe('extraDisplay', () => {
  it('shows the default for an entry without the attribute', () => {
    expect(extraDisplay(visibility, {}, 'de')).toBe('Überall sichtbar')
    expect(extraDisplay(visibility, undefined, 'en')).toBe('Visible everywhere')
  })

  it('shows the label of the stored option, falling back to its value', () => {
    expect(extraDisplay(visibility, { destinationIndicator: 'HideExternally' }, 'de')).toBe('Nur lokal')
    expect(extraDisplay(visibility, { destinationIndicator: 'HideExternally' }, 'en')).toBe('HideExternally')
  })

  it('shows a value outside the options as it is', () => {
    expect(extraDisplay(visibility, { destinationIndicator: 'Whatever' }, 'de')).toBe('Whatever')
  })

  it('shows free text as it is and nothing for an unset attribute without default', () => {
    expect(extraDisplay({ attr: 'title' }, { title: 'Dezernent' }, 'de')).toBe('Dezernent')
    expect(extraDisplay({ attr: 'title' }, {}, 'de')).toBe('')
  })
})
