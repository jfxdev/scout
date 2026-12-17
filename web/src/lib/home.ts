import type { Profile } from './api'

// The home page shows one tab per profile at /?perfil=<slug>. The slug is
// kept when a profile is renamed, so shared addresses stay valid.
export const profileParam = 'perfil'

export const profileHref = (slug: string) => `/?${new URLSearchParams({ [profileParam]: slug })}`

// chooseProfile picks the tab to show: the one in the address, otherwise the
// last one viewed in this browser, otherwise the first. An address naming an
// unknown profile is reported instead of silently showing another one.
export function chooseProfile(
  profiles: Profile[],
  requested: string | null,
  remembered: string | null,
): { profile?: Profile; missing: boolean } {
  if (requested) {
    const profile = profiles.find((p) => p.slug === requested)
    return { profile, missing: !profile }
  }
  return { profile: profiles.find((p) => p.slug === remembered) ?? profiles[0], missing: false }
}

const storageKey = 'scout.perfil'

// Storage may be unavailable (private mode, blocked cookies): the home then
// falls back to the first profile.
export function rememberedProfile(): string | null {
  try {
    return localStorage.getItem(storageKey)
  } catch {
    return null
  }
}

export function rememberProfile(slug: string) {
  try {
    localStorage.setItem(storageKey, slug)
  } catch {
    // Nothing to keep.
  }
}
