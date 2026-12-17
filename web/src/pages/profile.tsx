import { useDeferredValue, useState } from 'react'
import { Link, useParams } from 'react-router'
import { Badge } from '@/components/ui/badge'
import { Input } from '@/components/ui/input'
import { Empty, Failure, Loading, PageHeader, Picture } from '@/components/common'
import type { GameSummary, Profile } from '@/lib/api'
import { useLoad } from '@/lib/use-load'

export function ProfilePage() {
  const { id } = useParams()
  const [search, setSearch] = useState('')
  const query = useDeferredValue(search)
  const profiles = useLoad<Profile[]>('/api/profiles')
  const games = useLoad<GameSummary[]>(`/api/profiles/${id}/games?q=${encodeURIComponent(query)}`)
  const profile = profiles.data?.find((p) => String(p.id) === id)

  return (
    <>
      <PageHeader title={profile?.name ?? 'Perfil'} subtitle="Fichas geradas pelos feeds deste perfil.">
        <Input type="search" aria-label="Buscar ficha" placeholder="Buscar por título" className="w-full sm:w-64" value={search} onChange={(e) => setSearch(e.target.value)} />
      </PageHeader>
      {games.error && <Failure title="Não foi possível ler as fichas" message={games.error} retry={games.reload} />}
      {!games.data && !games.error && <Loading />}
      {games.data?.length === 0 && (
        <Empty>{query ? 'Nenhuma ficha com esse título.' : 'Nenhuma ficha ainda. Associe um feed a este perfil.'}</Empty>
      )}
      <ul className="grid grid-cols-2 gap-4 sm:grid-cols-3 lg:grid-cols-5">
        {games.data?.map((game) => (
          <li key={game.id}>
            <Link to={`/jogos/${game.id}`} className="group flex h-full flex-col overflow-hidden rounded-xl border bg-card focus-visible:ring-3 focus-visible:ring-ring/50">
              <Picture src={game.cover} alt={`Capa de ${game.title}`} className="aspect-[3/4] w-full transition-opacity group-hover:opacity-90" />
              <div className="flex flex-1 flex-col gap-1 p-3">
                <h2 className="leading-snug font-semibold break-words">{game.title}</h2>
                <p className="text-xs text-muted-foreground">{game.platforms.join(' · ') || 'Plataforma não informada'}</p>
                <div className="mt-auto flex flex-wrap gap-1 pt-2">
                  <Badge variant="secondary">{game.editions} {game.editions === 1 ? 'edição' : 'edições'}</Badge>
                  {game.torrents > 0 && <Badge>{game.torrents} {game.torrents === 1 ? 'torrent' : 'torrents'}</Badge>}
                  {game.incomplete && <Badge variant="outline">Incompleta</Badge>}
                </div>
              </div>
            </Link>
          </li>
        ))}
      </ul>
    </>
  )
}
