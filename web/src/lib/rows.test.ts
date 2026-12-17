import { describe, expect, it } from 'vitest'
import type { Link, Overview } from './api'
import { rows } from './rows'

const link = (over: Partial<Link> = {}): Link => ({
  id: 1, edition_id: 1, game_id: 1, game_title: 'Jogo de teste', profile_id: 1, worker_id: 'w1', worker_name: '', hash: 'aa',
  name: 'guardado', state: 'DOWNLOADING', progress: 10, last_seen_at: null, status: 'unknown', other_workers: [], torrent: null,
  ...over,
})

const overview = (over: Partial<Overview>): Overview => ({
  available: true, error: '', workers: [{ id: 'w1', name: 'Alfa', status: 'ACTIVE' }], unavailable_workers: [], torrents: [], links: [], ...over,
})

describe('rows', () => {
  it('keeps linked torrents visible while Gardarr is unavailable', () => {
    const result = rows(overview({ available: false, workers: [], links: [link()] }))
    expect(result).toHaveLength(1)
    expect(result[0]).toMatchObject({ name: 'guardado', torrent: null })
  })

  it('joins a link to the observed torrent ignoring hash case', () => {
    const torrent = { worker_id: 'w1', hash: 'aa', name: 'atual', state: 'UPLOADING', progress: 100, size: 1, category: '', download_speed: 0, upload_speed: 0 }
    const result = rows(overview({ torrents: [torrent], links: [link({ hash: 'AA', status: 'observed' })] }))
    expect(result).toHaveLength(1)
    expect(result[0].links).toHaveLength(1)
    expect(result[0]).toMatchObject({ name: 'atual', state: 'UPLOADING', torrent })
    expect(result[0].workerName).toBe('Alfa')
  })
})
