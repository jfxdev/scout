import { Pause, Play } from 'lucide-react'
import { type ReactNode, useState } from 'react'
import { Link as RouterLink } from 'react-router'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Progress } from '@/components/ui/progress'
import { act } from '@/components/common'
import { request, type Link, type Torrent } from '@/lib/api'
import { formatBytes, isPaused, linkStatusLabel, stateLabel } from '@/lib/format'

export function PauseButton({ torrent, onDone }: { torrent: Torrent; onDone: () => Promise<unknown> }) {
  const [busy, setBusy] = useState(false)
  const paused = isPaused(torrent.state)
  return (
    <Button
      variant="outline"
      size="sm"
      disabled={busy}
      onClick={async () => {
        setBusy(true)
        const path = `/api/torrents/${torrent.worker_id}/${torrent.hash}/${paused ? 'resume' : 'pause'}`
        await act(() => request('POST', path), paused ? 'Retomada solicitada' : 'Pausa solicitada')
        await onDone()
        setBusy(false)
      }}
    >
      {paused ? <Play aria-hidden /> : <Pause aria-hidden />}
      {paused ? 'Retomar' : 'Pausar'}
    </Button>
  )
}

export function TorrentCard({
  name,
  workerName,
  torrent,
  link,
  games,
  onDone,
  children,
}: {
  name: string
  workerName: string
  torrent: Torrent | null
  link?: Link
  // Links whose game pages are listed: one torrent may serve several editions.
  games?: Link[]
  onDone: () => Promise<unknown>
  children?: ReactNode
}) {
  const progress = torrent?.progress ?? link?.progress ?? 0
  const state = torrent?.state ?? link?.state ?? ''
  return (
    <div className="rounded-lg border bg-card p-3">
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div className="min-w-0 flex-1">
          <p className="font-medium break-all">{name || 'Torrent sem nome'}</p>
          <p className="text-xs text-muted-foreground">
            {workerName || 'Worker desconhecido'}
            {torrent && ` · ${formatBytes(torrent.size)}`}
            {torrent && torrent.download_speed > 0 && ` · ↓ ${formatBytes(torrent.download_speed)}/s`}
            {torrent && torrent.upload_speed > 0 && ` · ↑ ${formatBytes(torrent.upload_speed)}/s`}
          </p>
          {[...new Map(games?.map((g) => [g.game_id, g.game_title]))].map(([id, title]) => (
            <RouterLink key={id} className="mr-3 inline-block text-sm text-primary underline-offset-4 hover:underline" to={`/jogos/${id}`}>
              {title}
            </RouterLink>
          ))}
        </div>
        {link && link.status !== 'observed' ? (
          <Badge variant="destructive">{linkStatusLabel[link.status]}</Badge>
        ) : (
          <Badge variant="secondary">{stateLabel(state)}</Badge>
        )}
      </div>
      <div className="mt-2 flex items-center gap-2">
        <Progress value={progress} aria-label="Progresso" className="flex-1" />
        <span className="w-12 text-right text-xs tabular-nums">{Math.floor(progress)}%</span>
      </div>
      {link && link.status !== 'observed' && (
        <p className="mt-2 text-xs text-muted-foreground">
          O vínculo foi mantido. Último estado conhecido: {stateLabel(link.state)}.
        </p>
      )}
      <div className="mt-3 flex flex-wrap gap-2">
        {torrent && <PauseButton torrent={torrent} onDone={onDone} />}
        {children}
      </div>
    </div>
  )
}
