import { describe, expect, it } from 'vitest'
import type { Profile } from './api'
import { editionBlocked, editionSources, magnetLabel, pageBlocked, profileSources } from './sources'

const profile = (torrent_sources?: string[]): Profile =>
  ({ id: 1, slug: 's', name: 'S', kind: 'game', config: { torrent_sources }, feeds: 0, games: 0 }) as Profile

describe('profileSources', () => {
  it('keeps the order of the dialog and ignores unknown sources', () => {
    expect(profileSources(profile(['file', 'publication', 'colado']))).toEqual(['publication', 'file'])
    expect(profileSources(profile(['publication']))).toEqual(['publication'])
  })

  it('allows every source for a configuration without the setting', () => {
    expect(profileSources(profile())).toEqual(['publication', 'file'])
  })

  it('offers nothing without a profile', () => {
    expect(profileSources(undefined)).toEqual([])
  })
})

describe('editionSources', () => {
  it('offers the publication only when it carries a magnet', () => {
    expect(editionSources(['publication', 'file'], 0)).toEqual(['file'])
    expect(editionSources(['publication', 'file'], 2)).toEqual(['publication', 'file'])
    expect(editionSources(['publication'], 0)).toEqual([])
  })

  it('explains an edition without any source', () => {
    expect(editionBlocked(['publication'], 0)).toBe('A publicação não tem link de torrent.')
    expect(editionBlocked([], 3)).toBe('O perfil não permite nenhuma origem.')
    expect(editionBlocked(['publication'], 1)).toBe('')
    expect(editionBlocked(['file'], 0)).toBe('')
  })
})

describe('pageBlocked', () => {
  it('disables the shortcut of a page without editions', () => {
    expect(pageBlocked(['publication', 'file'], 0, 0)).toBe('Ficha sem edição.')
  })

  it('disables the shortcut when no edition can offer an allowed source', () => {
    expect(pageBlocked(['publication'], 1, 0)).toBe('A publicação não tem link de torrent.')
    expect(pageBlocked(['publication'], 3, 0)).toBe('As publicações não têm links de torrent.')
    expect(pageBlocked([], 1, 1)).toBe('O perfil não permite nenhuma origem.')
  })

  it('enables the shortcut when some edition can be used', () => {
    expect(pageBlocked(['publication'], 3, 1)).toBe('')
    expect(pageBlocked(['file'], 1, 0)).toBe('')
  })
})

describe('magnetLabel', () => {
  const hash = 'ABCDEF0123456789ABCDEF0123456789ABCDEF01'
  it('names a magnet by its display name and short info-hash', () => {
    expect(magnetLabel(`magnet:?xt=urn:btih:${hash}&dn=Jogo.de.teste.1.0`)).toBe('Jogo.de.teste.1.0 · abcdef01')
  })

  it('falls back to the info-hash', () => {
    expect(magnetLabel(`magnet:?xt=urn:btih:${hash}`)).toBe(`Info-hash ${hash.toLowerCase()}`)
  })
})
