// Typed access to the Scout API, served from the same origin.

export type Session = { mode: 'password' | 'oidc'; authenticated: boolean; csrf?: string }
export type Integration = { configured: boolean; available: boolean; error: string }
export type Status = { freshrss: Integration; gardarr: Integration }

export type Feed = {
  id: number
  title: string
  url: string
  site_url: string
  category: string
  profile_id: number
}

export type ProfileConfig = {
  default_platform?: string
  torrent_category?: string
  torrent_tags?: string[]
  label_aliases?: Record<string, string[]>
  torrent_sources?: ('publication' | 'file')[]
}
export type Profile = {
  id: number
  slug: string
  name: string
  kind: string
  config: ProfileConfig
  feeds: number
  games: number
}
export type Interpreter = { kind: string; label: string; fields: string[] }

export type Parsed = {
  title: string
  platform: string
  version: string
  missing: string[]
  status: 'complete' | 'partial' | 'unrecognized'
}
export type FeedItem = {
  id: string
  title: string
  url: string
  thumbnail: string
  published: string | null
  parsed: Parsed | null
  game_id: number
  // The edition of the publication, and what the add shortcut needs to know about its page.
  edition_id: number
  editions: number
  magnet_editions: number
  publication_id: number
}
export type FeedItems = { feed: Feed; items: FeedItem[]; continuation: string }
export type SyncResult = { read: number; new: number; updated: number; unrecognized: number }

export type GameSummary = {
  id: number
  title: string
  cover: string
  genres: string[]
  platforms: string[]
  editions: number
  // Editions with a publication magnet or torrent URL.
  magnet_editions: number
  torrents: number
  completed_torrents: number
  incomplete: boolean
  updated_at: string | null
}

export type Torrent = {
  worker_id: string
  hash: string
  name: string
  state: string
  progress: number
  size: number
  category: string
  download_speed: number
  upload_speed: number
}
export type Worker = { id: string; name: string; status: string }

export type LinkStatus = 'observed' | 'missing' | 'worker_unavailable' | 'worker_removed' | 'unknown'
export type Link = {
  id: number
  edition_id: number
  game_id: number
  game_title: string
  profile_id: number
  worker_id: string
  worker_name: string
  hash: string
  name: string
  state: string
  progress: number
  last_seen_at: string | null
  status: LinkStatus
  other_workers: string[]
  torrent: Torrent | null
}
export type Overview = {
  available: boolean
  error: string
  workers: Worker[]
  unavailable_workers: string[]
  torrents: Torrent[]
  links: Link[]
}

export type Source = {
  id: number
  feed_id: number
  feed_title: string
  title: string
  url: string
  published_at: string | null
}
export type Edition = {
  id: number
  platform: string
  version: string
  size: string
  magnets: string[]
  torrent_urls: string[]
  missing: string[]
  sources: Source[]
  links: Link[]
}
export type Game = {
  id: number
  profile_id: number
  title: string
  cover: string
  description: string
  genres: string[]
  developer: string
  year: number
  images: string[]
  incomplete: boolean
  editions: Edition[]
}
export type Attempt = {
  request_id: string
  edition_id: number
  worker_id: string
  status: 'pending' | 'confirmed' | 'failed' | 'unknown'
  message: string
  already_present?: boolean
}

export class ApiError extends Error {
  status: number
  constructor(status: number, message: string) {
    super(message)
    this.status = status
  }
}

let csrf = ''
let onSignedOut = () => {}
let generation = 0

export function configureSession(token: string | undefined, signedOut: () => void) {
  csrf = token ?? ''
  onSignedOut = signedOut
  generation++
}

export async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  const headers: Record<string, string> = {}
  const session = generation
  if (method !== 'GET' && csrf) headers['X-CSRF-Token'] = csrf
  let payload: BodyInit | undefined
  if (body instanceof FormData) {
    payload = body
  } else if (body !== undefined) {
    headers['Content-Type'] = 'application/json'
    payload = JSON.stringify(body)
  }
  let response: Response
  try {
    response = await fetch(path, { method, headers, body: payload, credentials: 'same-origin' })
  } catch {
    throw new ApiError(0, 'Sem conexão com o Scout.')
  }
  if (response.status === 204) return undefined as T
  const data = await response.json().catch(() => null)
  if (!response.ok) {
    // A late refusal of an earlier session must not end the current one.
    if (response.status === 401 && session === generation && !path.startsWith('/api/auth/')) onSignedOut()
    throw new ApiError(response.status, data?.error ?? `Falha na requisição (${response.status}).`)
  }
  return data as T
}
