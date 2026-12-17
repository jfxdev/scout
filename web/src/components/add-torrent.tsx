import { ArrowLeft, Plus } from 'lucide-react'
import { type FormEvent, useId, useRef, useState } from 'react'
import { toast } from 'sonner'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group'
import { act, Failure, Field, Loading } from '@/components/common'
import { request, type Attempt, type Edition, type Game, type Overview, type Profile } from '@/lib/api'
import { editionName } from '@/lib/format'
import {
  editionBlocked,
  editionSources,
  magnetLabel,
  pageBlocked,
  profileSources,
  sourceHint,
  sourceLabel,
  type TorrentSource,
} from '@/lib/sources'
import { useLoad } from '@/lib/use-load'

const newRequestId = () => Array.from(crypto.getRandomValues(new Uint8Array(16)), (b) => b.toString(16).padStart(2, '0')).join('')

// Choice is one option of a radio group, with its label and a description.
function Choice({ id, value, label, detail, disabled }: { id: string; value: string; label: string; detail?: string; disabled?: boolean }) {
  return (
    <Label
      htmlFor={id}
      className="items-start gap-3 rounded-lg border p-3 leading-normal font-normal has-data-checked:border-primary has-data-checked:bg-primary/5 has-disabled:cursor-not-allowed"
    >
      <RadioGroupItem id={id} value={value} disabled={disabled} aria-describedby={detail ? `${id}-detail` : undefined} className="mt-0.5" />
      <span className="grid min-w-0 gap-0.5">
        <span className="font-medium [overflow-wrap:anywhere]">{label}</span>
        {detail && (
          <span id={`${id}-detail`} className="text-xs text-muted-foreground [overflow-wrap:anywhere]">
            {detail}
          </span>
        )}
      </span>
    </Label>
  )
}

function ChooseEdition({
  game,
  allowed,
  hint,
  onChoose,
}: {
  game: Game
  allowed: TorrentSource[]
  hint?: number
  onChoose: (edition: Edition) => void
}) {
  // Nothing is preselected: the edition must be chosen, not fallen into.
  const [choice, setChoice] = useState('')
  const legend = useId()
  return (
    <>
      <DialogHeader>
        <DialogTitle>Adicionar torrent</DialogTitle>
        <DialogDescription className="[overflow-wrap:anywhere]">{game.title}. Escolha a edição que recebe o torrent.</DialogDescription>
      </DialogHeader>
      <form
        className="grid gap-4"
        onSubmit={(event) => {
          event.preventDefault()
          const edition = game.editions.find((e) => String(e.id) === choice)
          if (edition) onChoose(edition)
        }}
      >
        <fieldset className="grid gap-2">
          <legend id={legend} className="mb-2 text-sm font-medium">
            Edição
          </legend>
          <RadioGroup value={choice} onValueChange={setChoice} aria-labelledby={legend} required>
            {game.editions.map((edition) => {
              const blocked = editionBlocked(allowed, edition.magnets.length + edition.torrent_urls.length)
              const links = `${edition.links.length} ${edition.links.length === 1 ? 'torrent vinculado' : 'torrents vinculados'}`
              return (
                <Choice
                  key={edition.id}
                  id={`add-edition-${edition.id}`}
                  value={String(edition.id)}
                  label={editionName(edition)}
                  detail={blocked || [links, edition.id === hint && 'edição desta publicação'].filter(Boolean).join(' · ')}
                  disabled={!!blocked}
                />
              )
            })}
          </RadioGroup>
        </fieldset>
        <DialogFooter>
          <Button type="submit" disabled={!choice}>
            Continuar
          </Button>
        </DialogFooter>
      </form>
    </>
  )
}

function AddForm({
  game,
  edition,
  allowed,
  overview,
  profile,
  busy,
  setBusy,
  onBack,
  onClose,
  onDone,
}: {
  game: Game
  edition: Edition
  allowed: TorrentSource[]
  overview: Overview
  profile: Profile
  busy: boolean
  setBusy: (busy: boolean) => void
  onBack?: () => void
  onClose: () => void
  onDone: () => Promise<unknown>
}) {
  const sources = editionSources(allowed, edition.magnets.length + edition.torrent_urls.length)
  const workers = overview.workers.filter((w) => w.status === 'ACTIVE' && !overview.unavailable_workers.includes(w.id))
  const [worker, setWorker] = useState('')
  const [source, setSource] = useState<TorrentSource | undefined>(sources[0])
  // A single publication link needs no choice.
  const publicationLinks = [...edition.magnets, ...edition.torrent_urls]
  const [magnet, setMagnet] = useState(publicationLinks.length === 1 ? publicationLinks[0] : '')
  const [file, setFile] = useState<File>()
  const [category, setCategory] = useState(profile.config.torrent_category ?? '')
  // One id per intent: repeating the same submission never adds twice.
  const [requestId, setRequestId] = useState(newRequestId)
  const sending = useRef(false)
  const ids = useId()
  const change = (apply: () => void) => {
    apply()
    setRequestId(newRequestId())
  }
  const ready = !!worker && ((source === 'publication' && !!magnet) || (source === 'file' && !!file))

  async function submit(event: FormEvent) {
    event.preventDefault()
    if (!ready || sending.current) return
    sending.current = true
    const form = new FormData()
    form.set('request_id', requestId)
    form.set('worker_id', worker)
    form.set('category', category)
    form.set('tags', profile.config.torrent_tags?.join(',') ?? '')
    if (source === 'file' && file) form.set('torrent', file)
    else form.set(magnet.startsWith('magnet:') ? 'magnet_uri' : 'torrent_url', magnet)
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
    sending.current = false
    setBusy(false)
    if (ok) onClose()
  }

  return (
    <>
      <DialogHeader>
        <DialogTitle>Adicionar torrent</DialogTitle>
        <DialogDescription className="[overflow-wrap:anywhere]">
          {game.title} · {editionName(edition)}. O download começa no worker escolhido.
        </DialogDescription>
      </DialogHeader>
      {onBack && (
        <Button type="button" variant="ghost" size="sm" className="w-fit" disabled={busy} onClick={onBack}>
          <ArrowLeft aria-hidden />
          Trocar edição
        </Button>
      )}
      {!overview.available && <Failure title="Gardarr indisponível" message={overview.error} />}
      {sources.length === 0 ? (
        <Alert>
          <AlertDescription>{editionBlocked(allowed, edition.magnets.length + edition.torrent_urls.length)} Ajuste as origens no perfil.</AlertDescription>
        </Alert>
      ) : (
        <form className="grid gap-4" onSubmit={submit}>
          <Field label="Worker" htmlFor={`${ids}-worker`}>
            <NativeSelect id={`${ids}-worker`} className="w-full" required value={worker} onChange={(e) => change(() => setWorker(e.target.value))}>
              <NativeSelectOption value="">Escolha um worker</NativeSelectOption>
              {workers.map((w) => (
                <NativeSelectOption key={w.id} value={w.id}>
                  {w.name}
                </NativeSelectOption>
              ))}
            </NativeSelect>
          </Field>

          {sources.length > 1 ? (
            <fieldset className="grid gap-2">
              <legend id={`${ids}-source`} className="mb-2 text-sm font-medium">
                Origem
              </legend>
              <RadioGroup value={source} onValueChange={(value) => change(() => setSource(value as TorrentSource))} aria-labelledby={`${ids}-source`}>
                {sources.map((s) => (
                  <Choice key={s} id={`${ids}-source-${s}`} value={s} label={sourceLabel[s]} detail={sourceHint[s]} />
                ))}
              </RadioGroup>
            </fieldset>
          ) : (
            <p className="text-sm">
              <span className="font-medium">Origem:</span> {sourceLabel[sources[0]]}
            </p>
          )}

          {source === 'publication' &&
            (publicationLinks.length === 1 ? (
              <div className="grid gap-1.5">
                <p className="text-sm font-medium">Link da publicação</p>
                <p className="rounded-lg border bg-muted/50 p-3 text-sm [overflow-wrap:anywhere]">{publicationLinks[0].startsWith('magnet:') ? magnetLabel(publicationLinks[0]) : publicationLinks[0]}</p>
              </div>
            ) : (
              <fieldset className="grid gap-2">
                <legend id={`${ids}-magnet`} className="mb-2 text-sm font-medium">
                  Link da publicação
                </legend>
                <RadioGroup value={magnet} onValueChange={(value) => change(() => setMagnet(value))} aria-labelledby={`${ids}-magnet`}>
                  {publicationLinks.map((found, index) => (
                    <Choice key={found} id={`${ids}-magnet-${index}`} value={found} label={found.startsWith('magnet:') ? magnetLabel(found) : found} />
                  ))}
                </RadioGroup>
              </fieldset>
            ))}

          {source === 'file' && (
            <Field label="Arquivo .torrent" htmlFor={`${ids}-file`} hint="Até 5 MB.">
              <Input id={`${ids}-file`} type="file" accept=".torrent" required onChange={(e) => change(() => setFile(e.target.files?.[0]))} />
            </Field>
          )}

          <Field label="Categoria no Gardarr" htmlFor={`${ids}-category`} hint="Opcional. A grafia já usada no worker ou no Gardarr é mantida.">
            <Input id={`${ids}-category`} value={category} onChange={(e) => change(() => setCategory(e.target.value))} />
          </Field>
          <DialogFooter>
            <Button type="submit" disabled={busy || !overview.available || !ready}>
              {busy ? 'Enviando…' : 'Adicionar ao worker'}
            </Button>
          </DialogFooter>
        </form>
      )}
    </>
  )
}

// AddTorrentDialog adds a torrent to one edition of a page. With an edition
// given it goes straight to the form; otherwise a page with several editions
// asks for one first. Until the page and the torrents are read it shows their
// progress, so it can open from a list.
export function AddTorrentDialog({
  game,
  overview,
  profile,
  edition: given,
  hint,
  error,
  retry,
  onClose,
  onDone,
}: {
  game?: Game
  overview?: Overview
  profile?: Profile
  edition?: Edition
  // The edition of the publication the dialog was opened from.
  hint?: number
  error?: string
  retry?: () => void
  onClose: () => void
  onDone: () => Promise<unknown>
}) {
  const [busy, setBusy] = useState(false)
  const [chosen, setChosen] = useState<Edition>()
  const single = game?.editions.length === 1 ? game.editions[0] : undefined
  const edition = given ?? chosen ?? single
  const allowed = profileSources(profile)
  let body
  if (game && overview && profile) {
    body = edition ? (
      <AddForm
        key={edition.id}
        game={game}
        edition={edition}
        allowed={allowed}
        overview={overview}
        profile={profile}
        busy={busy}
        setBusy={setBusy}
        onBack={!given && !single ? () => setChosen(undefined) : undefined}
        onClose={onClose}
        onDone={onDone}
      />
    ) : (
      <ChooseEdition game={game} allowed={allowed} hint={hint} onChoose={setChosen} />
    )
  } else {
    body = (
      <>
        <DialogHeader>
          <DialogTitle>Adicionar torrent</DialogTitle>
          <DialogDescription>Lendo a ficha e os workers…</DialogDescription>
        </DialogHeader>
        {error ? <Failure title="Não foi possível preparar a adição" message={error} retry={retry} /> : <Loading />}
      </>
    )
  }
  return (
    <Dialog open onOpenChange={(open) => !open && !busy && onClose()}>
      <DialogContent className="max-h-[90svh] overflow-y-auto">{body}</DialogContent>
    </Dialog>
  )
}

// LoadedAddTorrent reads what the dialog needs when opened outside the page.
function LoadedAddTorrent({ gameId, profile, hint, onClose, onDone }: { gameId: number; profile: Profile; hint?: number; onClose: () => void; onDone: () => Promise<unknown> }) {
  const page = useLoad<{ game: Game }>(`/api/games/${gameId}`)
  const overview = useLoad<Overview>('/api/torrents')
  return (
    <AddTorrentDialog
      game={page.data?.game}
      overview={overview.data}
      profile={profile}
      hint={hint}
      error={page.error ?? overview.error}
      retry={() => {
        void page.reload()
        void overview.reload()
      }}
      onClose={onClose}
      onDone={async () => {
        await Promise.all([onDone(), overview.reload()])
      }}
    />
  )
}

// AddTorrentShortcut adds a torrent from a list, without opening the page. It
// is disabled, with the reason beside it, when nothing could be offered.
export function AddTorrentShortcut({
  gameId,
  title,
  profile,
  editions,
  magnetEditions,
  hint,
  className,
  onDone,
}: {
  gameId: number
  title: string
  profile?: Profile
  editions: number
  magnetEditions: number
  hint?: number
  className?: string
  onDone: () => Promise<unknown>
}) {
  const [open, setOpen] = useState(false)
  const reason = profile ? pageBlocked(profileSources(profile), editions, magnetEditions) : 'Lendo o perfil…'
  const described = useId()
  return (
    <div className={className}>
      <Button
        type="button"
        variant="outline"
        size="sm"
        className="w-full"
        disabled={!!reason}
        aria-label={`Adicionar torrent a ${title}`}
        aria-describedby={reason ? described : undefined}
        onClick={() => setOpen(true)}
      >
        <Plus aria-hidden />
        <span>Adicionar<span className="max-[400px]:hidden"> torrent</span></span>
      </Button>
      {reason && (
        <p id={described} className="mt-1 text-xs text-muted-foreground">
          {reason}
        </p>
      )}
      {open && profile && <LoadedAddTorrent gameId={gameId} profile={profile} hint={hint} onClose={() => setOpen(false)} onDone={onDone} />}
    </div>
  )
}
