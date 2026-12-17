import { describe, expect, it } from 'vitest'
import type { Profile } from './api'
import { chooseProfile, profileHref } from './home'

const profile = (id: number, slug: string): Profile => ({ id, slug, name: slug, kind: 'game', config: {}, feeds: 0, games: 0 })
const profiles = [profile(1, 'alfa'), profile(2, 'beta'), profile(3, 'gama')]

describe('chooseProfile', () => {
  it('shows the profile named in the address', () => {
    expect(chooseProfile(profiles, 'beta', 'gama')).toEqual({ profile: profiles[1], missing: false })
  })

  it('reports an address naming an unknown profile', () => {
    expect(chooseProfile(profiles, 'delta', 'gama')).toEqual({ profile: undefined, missing: true })
  })

  it('falls back to the last profile viewed, then to the first', () => {
    expect(chooseProfile(profiles, null, 'gama').profile).toBe(profiles[2])
    expect(chooseProfile(profiles, null, 'removido').profile).toBe(profiles[0])
    expect(chooseProfile(profiles, null, null).profile).toBe(profiles[0])
    expect(chooseProfile(profiles, '', null).profile).toBe(profiles[0])
  })

  it('has nothing to show without profiles', () => {
    expect(chooseProfile([], null, 'alfa')).toEqual({ profile: undefined, missing: false })
  })
})

describe('profileHref', () => {
  it('addresses a tab of the home page', () => {
    expect(profileHref('spoongirl')).toBe('/?perfil=spoongirl')
    expect(profileHref('jogos-2')).toBe('/?perfil=jogos-2')
  })
})
