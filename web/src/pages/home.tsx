import { useDeferredValue, useEffect, useRef, useState } from 'react'
import { Link, Navigate, useNavigate, useParams, useSearchParams } from 'react-router'
import { AddTorrentShortcut } from '@/components/add-torrent'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Empty, Failure, Loading, PageHeader, Picture } from '@/components/common'
import type { GameSummary, Profile } from '@/lib/api'
import { chooseProfile, profileHref, profileParam, rememberedProfile, rememberProfile } from '@/lib/home'
import { useLoad } from '@/lib/use-load'

function Games({ profile, query }: { profile: Profile; query: string }) {
  const games = useLoad<GameSummary[]>(`/api/profiles/${profile.id}/games?q=${encodeURIComponent(query)}`)
  return (
    <>
      {games.error && <Failure title="Não foi possível ler as fichas" message={games.error} retry={games.reload} />}
      {!games.data && !games.error && <Loading />}
      {games.data?.length === 0 && (
        <Empty>
          {query ? (
            'Nenhuma ficha com esse título.'
          ) : (
            <>
              Nenhuma ficha ainda.{' '}
              <Link className="text-primary underline-offset-4 hover:underline" to="/feeds">
                Associe um feed
              </Link>{' '}
              a este perfil.
            </>
          )}
        </Empty>
      )}
      <ul className="grid grid-cols-2 gap-4 sm:grid-cols-3 lg:grid-cols-5">
        {games.data?.map((game) => (
          <li key={game.id} className="flex flex-col overflow-hidden rounded-xl border bg-card">
            <Link to={`/jogos/${game.id}`} className="group flex flex-1 flex-col overflow-hidden rounded-xl focus-visible:ring-3 focus-visible:ring-ring/50">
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
            <AddTorrentShortcut className="px-3 pb-3" gameId={game.id} title={game.title} profile={profile} editions={game.editions} magnetEditions={game.magnet_editions} onDone={games.reload} />
          </li>
        ))}
      </ul>
    </>
  )
}

function NoProfile() {
  return (
    <Empty>
      <p>Nenhum perfil ainda. As fichas aparecem aqui quando um feed é associado a um perfil.</p>
      <div className="mt-4 flex flex-wrap justify-center gap-2">
        <Button asChild>
          <Link to="/perfis">Criar perfil</Link>
        </Button>
        <Button asChild variant="outline">
          <Link to="/feeds">Associar feed</Link>
        </Button>
      </div>
    </Empty>
  )
}

// HomePage lists the games of each profile, one tab per profile.
export function HomePage() {
  const profiles = useLoad<Profile[]>('/api/profiles')
  const [params] = useSearchParams()
  const navigate = useNavigate()
  const requested = params.get(profileParam)
  const { profile, missing } = profiles.data ? chooseProfile(profiles.data, requested, rememberedProfile()) : { missing: false }
  const slug = profile?.slug
  // The bar scrolls sideways on narrow screens: an address may open a tab out of view.
  const bar = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (!slug) return
    rememberProfile(slug)
    bar.current?.querySelector('[role=tab][data-state=active]')?.scrollIntoView({ block: 'nearest', inline: 'nearest' })
  }, [slug])

  // Each tab starts with an empty search.
  const [search, setSearch] = useState({ slug: '', text: '' })
  const text = search.slug === slug ? search.text : ''
  const deferred = useDeferredValue(search)
  const query = (p: Profile) => (deferred.slug === p.slug ? deferred.text : '')

  const list = profiles.data ?? []
  const single = list.length === 1
  return (
    <>
      <PageHeader
        title={single ? list[0].name : 'Fichas'}
        subtitle={single ? 'Fichas geradas pelos feeds deste perfil.' : 'Fichas geradas pelos feeds de cada perfil.'}
      >
        {profile && (
          <Input
            type="search"
            aria-label="Buscar ficha"
            placeholder="Buscar por título"
            className="w-full sm:w-64"
            value={text}
            onChange={(e) => setSearch({ slug: profile.slug, text: e.target.value })}
          />
        )}
      </PageHeader>
      {profiles.error && <Failure title="Não foi possível ler os perfis" message={profiles.error} retry={profiles.reload} />}
      {!profiles.data && !profiles.error && <Loading />}
      {profiles.data?.length === 0 && <NoProfile />}
      {list.length > 1 && (
        <Tabs value={slug ?? ''} onValueChange={(next) => navigate(profileHref(next), { replace: true })} className="gap-6">
          {/* Many profiles scroll sideways instead of wrapping. */}
          <div ref={bar} className="-mx-4 overflow-x-auto px-4 pb-[5px] sm:mx-0 sm:px-0">
            <TabsList variant="line" aria-label="Perfis" className="w-max min-w-full justify-start rounded-none border-b">
              {list.map((p) => (
                <TabsTrigger key={p.id} value={p.slug} className="flex-none px-3">
                  {p.name}
                  <span className="text-xs text-muted-foreground tabular-nums">{p.games}</span>
                </TabsTrigger>
              ))}
            </TabsList>
          </div>
          {list.map((p) => (
            <TabsContent key={p.id} value={p.slug} className="text-base">
              <Games profile={p} query={query(p)} />
            </TabsContent>
          ))}
        </Tabs>
      )}
      {single && profile && <Games profile={profile} query={query(profile)} />}
      {missing && (
        <Empty>
          Não há perfil com o endereço “{requested}”.{' '}
          <Link className="text-primary underline-offset-4 hover:underline" to="/">
            Ver as fichas
          </Link>
        </Empty>
      )}
    </>
  )
}

// ProfileRedirect keeps the former /perfis/{id} addresses working.
export function ProfileRedirect() {
  const { id } = useParams()
  const profiles = useLoad<Profile[]>('/api/profiles')
  if (profiles.error) return <Failure title="Não foi possível ler os perfis" message={profiles.error} retry={profiles.reload} />
  if (!profiles.data) return <Loading />
  const profile = profiles.data.find((p) => String(p.id) === id)
  return <Navigate to={profile ? profileHref(profile.slug) : '/'} replace />
}
