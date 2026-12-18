import { Apple, Bot, Check, CircleHelp, Download, Gamepad2, Grid2X2, Terminal } from 'lucide-react'
import { type ReactElement } from 'react'
import { Tooltip } from 'radix-ui'
import { Link } from 'react-router'
import { AddTorrentShortcut } from '@/components/add-torrent'
import { Picture } from '@/components/common'
import { Badge } from '@/components/ui/badge'
import type { GameSummary, Profile } from '@/lib/api'

const platformIcons = [
  { name: 'Windows', icon: Grid2X2, pattern: /\b(?:windows|win\s*(?:32|64|7|8|10|11)|pc)\b/i },
  { name: 'macOS', icon: Apple, pattern: /\b(?:mac\s*os(?:\s*x)?|os\s*x|mac|darwin)\b/i },
  { name: 'Linux', icon: Terminal, pattern: /\b(?:linux|steam\s*os)\b/i },
  { name: 'Android', icon: Bot, pattern: /\bandroid\b/i },
  { name: 'Switch', icon: Gamepad2, pattern: /\bswitch\b/i },
  { name: 'PlayStation 4', icon: Gamepad2, pattern: /\b(?:ps4|playstation\s*4)\b/i },
  { name: 'PlayStation 5', icon: Gamepad2, pattern: /\b(?:ps5|playstation\s*5)\b/i },
  { name: 'Xbox', icon: Gamepad2, pattern: /\bxbox\b/i },
]

function cardPlatforms(values: string[]) {
  const platforms = new Map<string, { name: string; icon: typeof CircleHelp }>()
  for (const value of values.flatMap((value) => value.split(/[,;|/+&·]|\s+(?:e|and|ou|or)\s+/i))) {
    const name = value.trim().replace(/\s+/g, ' ')
    if (!name) continue
    const recognized = platformIcons.filter(({ pattern }) => pattern.test(name))
    for (const platform of recognized.length ? recognized : [{ name, icon: CircleHelp }]) {
      const key = platform.name.toLowerCase()
      if (!platforms.has(key)) platforms.set(key, platform)
    }
  }
  return [...platforms.values()]
}

function IconTooltip({ label, children }: { label: string; children: ReactElement }) {
  return (
    <Tooltip.Root>
      <Tooltip.Trigger asChild>{children}</Tooltip.Trigger>
      <Tooltip.Portal>
        <Tooltip.Content sideOffset={6} collisionPadding={8} className="z-50 max-w-64 rounded-md border bg-popover px-2.5 py-1.5 text-xs text-popover-foreground shadow-md wrap-anywhere">
          {label}
        </Tooltip.Content>
      </Tooltip.Portal>
    </Tooltip.Root>
  )
}

function DownloadIndicator({ linked, completed }: { linked: number; completed: number }) {
  const linkCount = linked === 1 ? '1 torrent vinculado' : `${linked} torrents vinculados`
  const status = completed === 0 ? 'Conclusão pendente de confirmação' : `${completed} ${completed === 1 ? 'download concluído' : 'downloads concluídos'} na última leitura`
  const label = `${linkCount} · ${status}`
  return (
    <IconTooltip label={label}>
      <Badge
        role="img"
        tabIndex={0}
        aria-label={label}
        variant="secondary"
        className={completed > 0 ? 'bg-emerald-800 text-white dark:bg-emerald-300 dark:text-emerald-950' : undefined}
      >
        <Download aria-hidden />
        {completed > 0 && <Check aria-hidden />}
      </Badge>
    </IconTooltip>
  )
}

export function GameCard({ game, profile, onDone }: { game: GameSummary; profile: Profile; onDone: () => Promise<unknown> }) {
  const platforms = cardPlatforms(game.platforms)
  return (
    <li className="flex min-w-0 flex-col overflow-hidden rounded-xl border bg-card">
      <div className="group relative flex flex-1 flex-col">
        <Picture src={game.cover} alt="" className="aspect-[3/4] w-full transition-opacity group-has-[a:hover]:opacity-90" />
        <div className="flex flex-1 flex-col gap-2 p-3">
          <h2 className="leading-snug font-semibold">
            <Link
              to={`/jogos/${game.id}`}
              title={game.title}
              className="line-clamp-4 wrap-anywhere after:absolute after:inset-0 after:rounded-t-xl after:content-[''] focus-visible:outline-none focus-visible:after:inset-ring-2 focus-visible:after:inset-ring-ring"
            >
              {game.title}
            </Link>
          </h2>
          {platforms.length > 0 && (
            <div role="group" aria-label="Plataformas" className="absolute top-2 right-2 z-10 flex max-w-[calc(100%-1rem)] flex-wrap justify-end gap-0.5 rounded-md bg-zinc-950 p-0.5 text-white shadow-sm ring-1 ring-white/25">
              {platforms.map(({ name, icon: Icon }) => (
                <IconTooltip key={name} label={name}>
                  <span role="img" aria-label={name} tabIndex={0} className="inline-flex size-6 items-center justify-center rounded-sm hover:bg-white/20 focus-visible:bg-white/20 focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-white">
                    <Icon className="size-4" aria-hidden />
                  </span>
                </IconTooltip>
              ))}
            </div>
          )}
          <div className="mt-auto flex flex-wrap items-center gap-1">
            <Badge variant="secondary">{game.editions} {game.editions === 1 ? 'edição' : 'edições'}</Badge>
            {game.torrents > 0 && (
              <div className="relative z-10 flex">
                <DownloadIndicator linked={game.torrents} completed={game.completed_torrents} />
              </div>
            )}
            {game.incomplete && <Badge variant="outline">Incompleta</Badge>}
          </div>
        </div>
      </div>
      <AddTorrentShortcut className="px-3 pb-3" gameId={game.id} title={game.title} profile={profile} editions={game.editions} magnetEditions={game.magnet_editions} onDone={onDone} />
    </li>
  )
}
