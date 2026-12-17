import { ArrowRightLeft, ExternalLink, Link2, Plus, Unlink } from 'lucide-react'
import { type FormEvent, useEffect, useRef, useState } from 'react'
import { Link as RouterLink, useNavigate, useParams } from 'react-router'
import { toast } from 'sonner'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { Textarea } from '@/components/ui/textarea'
import { act, Confirm, Failure, Field, Loading, Picture } from '@/components/common'
import { TorrentCard } from '@/components/torrent-row'
import { request, type Attempt, type Edition, type Game, type GameSummary, type Link, type Overview, type Profile, type Torrent } from '@/lib/api'
import { fieldList, formatDate, stateLabel } from '@/lib/format'
import { profileHref } from '@/lib/home'
import { useLoad } from '@/lib/use-load'

const editionName = (edition: Edition) =>
  [edition.platform || 'Plataforma não informada', edition.version ? `versão ${edition.version}` : 'versão não informada', edition.size]
    .filter(Boolean)
    .join(' · ')

// PickTorrent links an existing torrent, or reassigns a link to another one.
function PickTorrent({
  title,
  overview,
  preferredHash,
  onPick,
  onClose,
}: {
  title: string
  overview: Overview
  preferredHash?: string
  onPick: (torrent: Torrent) => Promise<boolean>
  onClose: () => void
}) {
  const [search, setSearch] = useState('')
  const [busy, setBusy] = useState(false)
  // Set before the next render, so a second click cannot start a second write.
  const picking = useRef(false)
  async function pick(torrent: Torrent) {
    if (picking.current) return
    picking.current = true
    setBusy(true)
    if (await onPick(torrent)) {
      onClose()
      return
    }
    picking.current = false
    setBusy(false)
  }
  const names = new Map(overview.workers.map((w) => [w.id, w.name]))
  const matches = overview.torrents
    .filter((t) => `${t.name} ${t.hash}`.toLowerCase().includes(search.toLowerCase()))
    .sort((a, b) => Number(b.hash === preferredHash) - Number(a.hash === preferredHash) || a.name.localeCompare(b.name))
  return (
    <Dialog open onOpenChange={(open) => !open && !busy && onClose()}>
      <DialogContent className="max-h-[90svh] overflow-y-auto">
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
          <DialogDescription>Nada é baixado: apenas o vínculo é registrado no Scout.</DialogDescription>
        </DialogHeader>
        {!overview.available && <Failure title="Gardarr indisponível" message={overview.error} />}
        <Input type="search" aria-label="Buscar torrent" placeholder="Nome ou info-hash" value={search} onChange={(e) => setSearch(e.target.value)} />
        <ul className="grid gap-2">
          {matches.slice(0, 50).map((torrent) => (
            <li key={`${torrent.worker_id}/${torrent.hash}`}>
              <button
                type="button"
                className="w-full rounded-lg border p-3 text-left hover:bg-muted focus-visible:ring-3 focus-visible:ring-ring/50"
                disabled={busy}
                onClick={() => void pick(torrent)}
              >
                <span className="block font-medium break-all">{torrent.name}</span>
                <span className="text-xs text-muted-foreground">
                  {names.get(torrent.worker_id)} · {stateLabel(torrent.state)} · {Math.floor(torrent.progress)}%
                  {torrent.hash === preferredHash && ' · mesmo info-hash'}
                </span>
              </button>
            </li>
          ))}
        </ul>
        {overview.available && matches.length === 0 && <p className="text-sm text-muted-foreground">Nenhum torrent encontrado.</p>}
      </DialogContent>
    </Dialog>
  )
}

const newRequestId = () => Array.from(crypto.getRandomValues(new Uint8Array(16)), (b) => b.toString(16).padStart(2, '0')).join('')

function AddTorrent({
  edition,
  overview,
  profile,
  onClose,
  onDone,
}: {
  edition: Edition
  overview: Overview
  profile?: Profile
  onClose: () => void
  onDone: () => Promise<unknown>
}) {
  const workers = overview.workers.filter((w) => w.status === 'ACTIVE' && !overview.unavailable_workers.includes(w.id))
  const [worker, setWorker] = useState('')
  const [magnet, setMagnet] = useState('')
  const [file, setFile] = useState<File>()
  const [category, setCategory] = useState(profile?.config.torrent_category ?? '')
  const [busy, setBusy] = useState(false)
  // One id per intent: repeating the same submission never adds twice.
  const [requestId, setRequestId] = useState(newRequestId)
  const change = (apply: () => void) => {
    apply()
    setRequestId(newRequestId())
  }

  async function submit(event: FormEvent) {
    event.preventDefault()
    if (!magnet === !file) {
      toast.error('Informe um link magnet ou um arquivo .torrent, não os dois.')
      return
    }
    const form = new FormData()
    form.set('request_id', requestId)
    form.set('worker_id', worker)
    form.set('category', category)
    form.set('tags', profile?.config.torrent_tags?.join(',') ?? '')
    if (file) form.set('torrent', file)
    else form.set('magnet_uri', magnet.trim())
    setBusy(true)
    const ok = await act(async () => {
      const attempt = await request<Attempt>('POST', `/api/editions/${edition.id}/torrents`, form)
      if (attempt.status === 'failed') {
        // A refused request is final: the next submission is a new one.
        setRequestId(newRequestId())
        throw new Error(attempt.message || 'O Gardarr recusou a adição.')
      }
      if (attempt.status === 'confirmed') {
        toast.success(attempt.already_present ? 'O torrent já estava no worker e foi vinculado.' : 'Torrent adicionado e vinculado.')
      } else {
        toast.warning(attempt.message || 'Resultado não confirmado.')
      }
    })
    await onDone()
    setBusy(false)
    if (ok) onClose()
  }

  return (
    <Dialog open onOpenChange={(open) => !open && !busy && onClose()}>
      <DialogContent className="max-h-[90svh] overflow-y-auto">
        <DialogHeader>
          <DialogTitle>Adicionar torrent</DialogTitle>
          <DialogDescription>{editionName(edition)}. O download começa no worker escolhido.</DialogDescription>
        </DialogHeader>
        {!overview.available && <Failure title="Gardarr indisponível" message={overview.error} />}
        <form className="grid gap-4" onSubmit={submit}>
          <Field label="Worker" htmlFor="add-worker">
            <NativeSelect id="add-worker" className="w-full" required value={worker} onChange={(e) => change(() => setWorker(e.target.value))}>
              <NativeSelectOption value="">Escolha um worker</NativeSelectOption>
              {workers.map((w) => (
                <NativeSelectOption key={w.id} value={w.id}>{w.name}</NativeSelectOption>
              ))}
            </NativeSelect>
          </Field>
          <Field label="Link magnet" htmlFor="add-magnet">
            <Textarea id="add-magnet" rows={3} className="break-all" value={magnet} onChange={(e) => change(() => setMagnet(e.target.value))} />
          </Field>
          {edition.magnets.map((found, index) => (
            <Button key={found} type="button" variant="outline" size="sm" onClick={() => change(() => setMagnet(found))}>
              Usar magnet da publicação{edition.magnets.length > 1 ? ` ${index + 1}` : ''}
            </Button>
          ))}
          <Field label="Ou arquivo .torrent" htmlFor="add-file">
            <Input id="add-file" type="file" accept=".torrent" onChange={(e) => change(() => setFile(e.target.files?.[0]))} />
          </Field>
          <Field label="Categoria no Gardarr" htmlFor="add-category" hint="Opcional. A grafia já usada no worker ou no Gardarr é mantida.">
            <Input id="add-category" value={category} onChange={(e) => change(() => setCategory(e.target.value))} />
          </Field>
          <DialogFooter>
            <Button type="submit" disabled={busy || !overview.available}>
              {busy ? 'Enviando…' : 'Adicionar ao worker'}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

function MoveEdition({ game, edition, onClose, onDone }: { game: Game; edition: Edition; onClose: () => void; onDone: (game: number) => void }) {
  const games = useLoad<GameSummary[]>(`/api/profiles/${game.profile_id}/games`)
  // Nothing is preselected: a split must be chosen, not fallen into.
  const [target, setTarget] = useState('')
  const [busy, setBusy] = useState(false)
  const moving = useRef(false)
  async function move() {
    if (moving.current) return
    moving.current = true
    setBusy(true)
    const ok = await act(async () => {
      const moved = await request<{ game_id: number }>('POST', `/api/editions/${edition.id}/move`, { game_id: Number(target) })
      onDone(moved.game_id)
    }, 'Edição movida')
    if (!ok) {
      moving.current = false
      setBusy(false)
    }
  }
  return (
    <Dialog open onOpenChange={(open) => !open && !busy && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Mover edição</DialogTitle>
          <DialogDescription>Publicações e torrents acompanham a edição. Use para separar ou juntar jogos.</DialogDescription>
        </DialogHeader>
        {games.error && <Failure title="Não foi possível listar as fichas" message={games.error} retry={games.reload} />}
        <Field label="Destino" htmlFor="move-target">
          <NativeSelect id="move-target" className="w-full" value={target} disabled={busy} onChange={(e) => setTarget(e.target.value)}>
            <NativeSelectOption value="">Escolha o destino</NativeSelectOption>
            <NativeSelectOption value="0">Nova ficha separada</NativeSelectOption>
            {games.data
              ?.filter((g) => g.id !== game.id)
              .map((g) => (
                <NativeSelectOption key={g.id} value={g.id}>
                  {g.title} ({g.platforms.join(', ') || 'sem plataforma'}, ficha {g.id})
                </NativeSelectOption>
              ))}
          </NativeSelect>
        </Field>
        <DialogFooter>
          <Button disabled={busy || !target} onClick={() => void move()}>
            Mover
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

function AttemptAlert({ attempt, workerName, refresh }: { attempt: Attempt; workerName: string; refresh: () => Promise<unknown> }) {
  const [busy, setBusy] = useState(false)
  const running = useRef(false)
  async function run(work: () => Promise<unknown>) {
    if (running.current) return
    running.current = true
    setBusy(true)
    await act(work)
    await refresh()
    running.current = false
    setBusy(false)
  }
  return (
    <Alert>
      <AlertTitle>Adição sem confirmação em {workerName}</AlertTitle>
      <AlertDescription>
        {attempt.message}
        <div className="mt-2 flex gap-2">
          <Button
            size="sm"
            disabled={busy}
            onClick={() =>
              void run(async () => {
                const checked = await request<Attempt>('POST', `/api/attempts/${attempt.request_id}/check`)
                if (checked.status === 'confirmed') toast.success('Torrent encontrado e vinculado.')
                else toast.warning(checked.message)
              })
            }
          >
            Verificar novamente
          </Button>
          <Button size="sm" variant="ghost" disabled={busy} onClick={() => void run(() => request('DELETE', `/api/attempts/${attempt.request_id}`))}>
            Dispensar aviso
          </Button>
        </div>
      </AlertDescription>
    </Alert>
  )
}

type Open =
  | { kind: 'link' | 'add' | 'move'; edition: Edition }
  | { kind: 'reassign'; link: Link }
  | { kind: 'unlink'; link: Link }

export function GamePage() {
  const { id = '' } = useParams()
  // Dialogs and their targets belong to one game: another one starts afresh.
  return <GameView key={id} id={id} />
}

function GameView({ id }: { id: string }) {
  const navigate = useNavigate()
  // A write that finishes after the operator left must not move them.
  const mounted = useRef(true)
  useEffect(() => {
    mounted.current = true
    return () => {
      mounted.current = false
    }
  }, [])
  const page = useLoad<{ game: Game; attempts: Attempt[] }>(`/api/games/${id}`)
  const overview = useLoad<Overview>('/api/torrents', 5000)
  const profiles = useLoad<Profile[]>('/api/profiles')
  const [open, setOpen] = useState<Open>()

  if (page.error && !page.data) return <Failure title="Não foi possível abrir a ficha" message={page.error} retry={page.reload} />
  if (!page.data) return <Loading />

  const { game, attempts } = page.data
  const profile = profiles.data?.find((p) => p.id === game.profile_id)
  const refresh = async () => {
    await Promise.all([page.reload(), overview.reload()])
  }
  // Live state comes from the overview; the page holds the stored links.
  const live = new Map(overview.data?.links.map((l) => [l.id, l]))
  const workerNames = new Map(overview.data?.workers.map((w) => [w.id, w.name]))
  const close = () => setOpen(undefined)

  return (
    <article>
      <RouterLink to={profile ? profileHref(profile.slug) : `/perfis/${game.profile_id}`} className="text-sm text-muted-foreground hover:text-foreground">
        ← {profile?.name ?? 'Perfil'}
      </RouterLink>
      <div className="mt-3 empty:hidden">
        {page.error && <Failure title="A ficha pode estar desatualizada" message={page.error} retry={page.reload} />}
        {overview.error && <Failure title="Não foi possível ler os torrents" message={overview.error} retry={overview.reload} />}
        {profiles.error && <Failure title="Não foi possível ler o perfil" message={profiles.error} retry={profiles.reload} />}
      </div>
      <div className="mt-3 grid gap-6 md:grid-cols-[16rem_1fr]">
        <Picture src={game.cover} alt={`Capa de ${game.title}`} className="mx-auto aspect-[3/4] w-48 rounded-xl border md:w-full" />
        <div className="min-w-0">
          <h1 className="text-3xl font-semibold tracking-tight break-words">{game.title}</h1>
          <p className="mt-1 text-muted-foreground">
            {[game.developer, game.year || ''].filter(Boolean).join(' · ') || 'Desenvolvedor e ano não informados'}
          </p>
          <div className="mt-3 flex flex-wrap gap-1">
            {game.genres.map((genre) => (
              <Badge key={genre} variant="secondary">{genre}</Badge>
            ))}
            {game.genres.length === 0 && <Badge variant="outline">Gênero não informado</Badge>}
            {game.incomplete && <Badge variant="outline">Dados incompletos</Badge>}
          </div>
          <p className="mt-4 max-w-prose leading-relaxed break-words whitespace-pre-line">
            {game.description || 'Sem descrição disponível nas publicações.'}
          </p>
        </div>
      </div>

      {game.images.length > 0 && (
        <ul className="mt-6 flex snap-x gap-3 overflow-x-auto pb-2" aria-label="Imagens">
          {game.images.map((image, index) => (
            <li key={image} className="shrink-0 snap-start">
              <Picture src={image} alt={`Imagem ${index + 1} de ${game.title}`} className="h-36 w-64 rounded-lg border" />
            </li>
          ))}
        </ul>
      )}

      <h2 className="mt-8 mb-3 text-xl font-semibold">Edições ({game.editions.length})</h2>
      <div className="grid gap-4">
        {game.editions.map((edition) => (
          <Card key={edition.id}>
            <CardHeader>
              <CardTitle className="break-words">{editionName(edition)}</CardTitle>
              {edition.missing.length > 0 && <p className="text-xs text-muted-foreground">Falta: {fieldList(edition.missing)}.</p>}
            </CardHeader>
            <CardContent className="grid gap-4">
              <div>
                <h3 className="mb-1 text-sm font-medium">Origem</h3>
                <ul className="grid gap-1 text-sm">
                  {edition.sources.map((source) => (
                    <li key={source.id} className="flex flex-wrap items-center gap-x-2 text-muted-foreground">
                      <span className="break-words">{source.title}</span>
                      <span>· {source.feed_title} · {formatDate(source.published_at)}</span>
                      {source.url && (
                        <a href={source.url} target="_blank" rel="noopener noreferrer" className="inline-flex items-center gap-1 text-primary underline-offset-4 hover:underline">
                          <ExternalLink className="size-3" aria-hidden />
                          publicação
                        </a>
                      )}
                    </li>
                  ))}
                </ul>
              </div>

              {attempts
                .filter((a) => a.edition_id === edition.id)
                .map((attempt) => (
                  <AttemptAlert
                    key={attempt.request_id}
                    attempt={attempt}
                    workerName={workerNames.get(attempt.worker_id) ?? 'um worker'}
                    refresh={refresh}
                  />
                ))}

              <div>
                <h3 className="mb-2 text-sm font-medium">Torrents</h3>
                {edition.links.length === 0 && <p className="text-sm text-muted-foreground">Nenhum torrent vinculado.</p>}
                <ul className="grid gap-2">
                  {edition.links.map((stored) => {
                    const current = live.get(stored.id)
                    // The overview may be older than the page: only the same instance applies.
                    const link =
                      current?.worker_id === stored.worker_id && current.hash === stored.hash
                        ? current
                        : { ...stored, worker_name: workerNames.get(stored.worker_id) ?? '' }
                    return (
                      <li key={stored.id}>
                        <TorrentCard name={link.name} workerName={link.worker_name} torrent={link.torrent} link={link} onDone={refresh}>
                          <Button variant="ghost" size="sm" onClick={() => setOpen({ kind: 'reassign', link })}>
                            <ArrowRightLeft aria-hidden />
                            Reatribuir
                          </Button>
                          <Button variant="ghost" size="sm" onClick={() => setOpen({ kind: 'unlink', link })}>
                            <Unlink aria-hidden />
                            Desvincular
                          </Button>
                        </TorrentCard>
                      </li>
                    )
                  })}
                </ul>
              </div>

              <div className="flex flex-wrap gap-2">
                <Button variant="outline" onClick={() => setOpen({ kind: 'link', edition })} disabled={!overview.data}>
                  <Link2 aria-hidden />
                  Vincular existente
                </Button>
                <Button onClick={() => setOpen({ kind: 'add', edition })} disabled={!overview.data || !profiles.data}>
                  <Plus aria-hidden />
                  Adicionar torrent
                </Button>
                <Button variant="ghost" onClick={() => setOpen({ kind: 'move', edition })}>
                  Mover edição
                </Button>
              </div>
            </CardContent>
          </Card>
        ))}
      </div>

      {overview.data && open?.kind === 'link' && (
        <PickTorrent
          title="Vincular torrent existente"
          overview={overview.data}
          onClose={close}
          onPick={async (t) => {
            const ok = await act(
              () => request('POST', `/api/editions/${open.edition.id}/links`, { worker_id: t.worker_id, hash: t.hash }),
              'Torrent vinculado',
            )
            await refresh()
            return ok
          }}
        />
      )}
      {overview.data && open?.kind === 'reassign' && (
        <PickTorrent
          title="Reatribuir vínculo"
          overview={overview.data}
          preferredHash={open.link.hash}
          onClose={close}
          onPick={async (t) => {
            const ok = await act(
              () => request('PATCH', `/api/links/${open.link.id}`, { worker_id: t.worker_id, hash: t.hash }),
              'Vínculo reatribuído',
            )
            await refresh()
            return ok
          }}
        />
      )}
      {overview.data && open?.kind === 'add' && (
        <AddTorrent edition={open.edition} overview={overview.data} profile={profile} onClose={close} onDone={refresh} />
      )}
      {open?.kind === 'move' && (
        <MoveEdition
          game={game}
          edition={open.edition}
          onClose={close}
          onDone={(target) => {
            if (!mounted.current) return
            close()
            if (target === game.id) void refresh()
            else navigate(`/jogos/${target}`)
          }}
        />
      )}
      <Confirm
        open={open?.kind === 'unlink'}
        title="Desvincular torrent?"
        description="O Scout esquece o vínculo. O torrent e os arquivos continuam no Gardarr."
        action="Desvincular"
        onClose={close}
        onConfirm={async () => {
          if (open?.kind === 'unlink') await act(() => request('DELETE', `/api/links/${open.link.id}`), 'Vínculo removido')
          await refresh()
        }}
      />
    </article>
  )
}
