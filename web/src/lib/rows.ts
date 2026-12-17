import type { Link, Overview, Torrent } from './api'

type Row = { key: string; name: string; workerId: string; workerName: string; state: string; torrent: Torrent | null; links: Link[] }

// rows merges observed torrents with links whose torrent is not observed, so an
// outage never hides what was linked.
export function rows(data: Overview): Row[] {
  const names = new Map(data.workers.map((w) => [w.id, w.name]))
  const key = (worker: string, hash: string) => `${worker}/${hash.toLowerCase()}`
  const result = new Map<string, Row>()
  for (const torrent of data.torrents) {
    result.set(key(torrent.worker_id, torrent.hash), {
      key: key(torrent.worker_id, torrent.hash),
      name: torrent.name,
      workerId: torrent.worker_id,
      workerName: names.get(torrent.worker_id) ?? '',
      state: torrent.state,
      torrent,
      links: [],
    })
  }
  for (const link of data.links) {
    const id = key(link.worker_id, link.hash)
    const row = result.get(id) ?? {
      key: id,
      name: link.name,
      workerId: link.worker_id,
      workerName: link.worker_name || names.get(link.worker_id) || '',
      state: link.state,
      torrent: null,
      links: [],
    }
    row.links.push(link)
    result.set(id, row)
  }
  return [...result.values()]
}
