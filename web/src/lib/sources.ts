import type { Profile } from './api'

// Where a torrent added by the operator may come from. Each profile chooses
// the sources its add dialog offers; the API refuses the others.
export type TorrentSource = 'publication' | 'file'

export const allSources: TorrentSource[] = ['publication', 'file']

export const sourceLabel: Record<TorrentSource, string> = {
  publication: 'Links da publicação',
  file: 'Arquivo .torrent pessoal',
}

export const sourceHint: Record<TorrentSource, string> = {
  publication: 'Magnets e arquivos .torrent encontrados na publicação de origem da edição.',
  file: 'Envio de um arquivo .torrent próprio.',
}

// profileSources returns the sources a profile allows. The API always says;
// without a profile nothing is offered.
export function profileSources(profile: Profile | undefined): TorrentSource[] {
  if (!profile) return []
  return allSources.filter((source) => (profile.config.torrent_sources ?? allSources).includes(source))
}

// editionSources lists what the dialog can offer for an edition: the
// publication's links only exist when a publication carries a magnet.
export function editionSources(allowed: TorrentSource[], magnets: number): TorrentSource[] {
  return allowed.filter((source) => source === 'file' || magnets > 0)
}

// editionBlocked explains why nothing can be added to an edition, or is empty.
export function editionBlocked(allowed: TorrentSource[], magnets: number): string {
  if (allowed.length === 0) return 'O perfil não permite nenhuma origem.'
  if (editionSources(allowed, magnets).length === 0) return 'A publicação não tem link de torrent.'
  return ''
}

// pageBlocked explains why the add shortcut of a page is disabled, or is empty.
export function pageBlocked(allowed: TorrentSource[], editions: number, magnetEditions: number): string {
  if (editions === 0) return 'Ficha sem edição.'
  if (allowed.length === 0) return 'O perfil não permite nenhuma origem.'
  if (!allowed.includes('file') && magnetEditions === 0) return editions === 1 ? 'A publicação não tem link de torrent.' : 'As publicações não têm links de torrent.'
  return ''
}

// magnetLabel names a magnet by its display name, falling back to the info-hash.
export function magnetLabel(uri: string): string {
  const query = new URLSearchParams(uri.slice(uri.indexOf('?') + 1))
  const name = query.get('dn')?.trim()
  const hash = query.getAll('xt').find((xt) => xt.toLowerCase().startsWith('urn:btih:'))?.slice(9)
  if (name) return hash ? `${name} · ${hash.slice(0, 8).toLowerCase()}` : name
  return hash ? `Info-hash ${hash.toLowerCase()}` : 'Magnet sem nome'
}
