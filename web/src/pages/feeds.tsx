import { List, Pencil, Plus, Trash2 } from 'lucide-react'
import { type FormEvent, useState } from 'react'
import { Link } from 'react-router'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { act, Confirm, Empty, Failure, Field, Loading, PageHeader } from '@/components/common'
import { request, type Feed, type Profile } from '@/lib/api'
import { useLoad } from '@/lib/use-load'

export function ProfileOptions({ profiles }: { profiles: Profile[] }) {
  return (
    <>
      <NativeSelectOption value="0">Sem perfil</NativeSelectOption>
      {profiles.map((profile) => (
        <NativeSelectOption key={profile.id} value={profile.id}>
          {profile.name}
        </NativeSelectOption>
      ))}
    </>
  )
}

function FeedDialog({
  feed,
  categories,
  profiles,
  onClose,
  onSaved,
}: {
  feed: Feed | 'new'
  categories: string[]
  profiles: Profile[]
  onClose: () => void
  onSaved: () => Promise<unknown>
}) {
  const creating = feed === 'new'
  const [url, setUrl] = useState('')
  const [title, setTitle] = useState(creating ? '' : feed.title)
  const [category, setCategory] = useState(creating ? '' : feed.category)
  const [profile, setProfile] = useState('0')
  const [busy, setBusy] = useState(false)

  async function submit(event: FormEvent) {
    event.preventDefault()
    setBusy(true)
    const ok = await act(
      () =>
        creating
          ? request('POST', '/api/feeds', { url, title, category, profile_id: Number(profile) })
          : request('PATCH', `/api/feeds/${feed.id}`, { title, category }),
      creating ? 'Feed cadastrado' : 'Feed atualizado',
    )
    setBusy(false)
    // A feed may have been created even when a later step failed.
    await onSaved()
    if (ok) onClose()
  }

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{creating ? 'Adicionar feed' : 'Editar feed'}</DialogTitle>
          <DialogDescription>A assinatura é mantida pelo FreshRSS.</DialogDescription>
        </DialogHeader>
        <form className="grid gap-4" onSubmit={submit}>
          {creating && (
            <Field label="Endereço do feed" htmlFor="feed-url">
              <Input id="feed-url" type="url" required placeholder="https://…" value={url} onChange={(e) => setUrl(e.target.value)} />
            </Field>
          )}
          <Field label="Nome" htmlFor="feed-title" hint={creating ? 'Opcional: usa o nome informado pelo feed.' : undefined}>
            <Input id="feed-title" required={!creating} maxLength={200} value={title} onChange={(e) => setTitle(e.target.value)} />
          </Field>
          <Field label="Categoria" htmlFor="feed-category">
            <Input id="feed-category" list="categories" maxLength={100} value={category} onChange={(e) => setCategory(e.target.value)} />
            <datalist id="categories">
              {categories.map((name) => (
                <option key={name} value={name} />
              ))}
            </datalist>
          </Field>
          {creating && (
            <Field label="Perfil" htmlFor="feed-profile">
              <NativeSelect id="feed-profile" className="w-full" value={profile} onChange={(e) => setProfile(e.target.value)}>
                <ProfileOptions profiles={profiles} />
              </NativeSelect>
            </Field>
          )}
          <DialogFooter>
            <Button type="submit" disabled={busy}>
              Salvar
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

export function FeedsPage() {
  const feeds = useLoad<{ feeds: Feed[]; categories: string[] }>('/api/feeds')
  const profiles = useLoad<Profile[]>('/api/profiles')
  const [editing, setEditing] = useState<Feed | 'new'>()
  const [removing, setRemoving] = useState<Feed>()
  const [changing, setChanging] = useState<{ feed: Feed; profile: number }>()
  const [assigning, setAssigning] = useState<ReadonlySet<number>>(new Set())

  // One assignment per feed at a time: the last choice shown is the one saved.
  async function assign(feed: Feed, profile: number) {
    setAssigning((current) => new Set(current).add(feed.id))
    const ok = await act(() => request('PUT', `/api/feeds/${feed.id}/profile`, { profile_id: profile }), 'Associação salva')
    await feeds.reload()
    if (ok && profile) {
      await act(() => request('POST', `/api/feeds/${feed.id}/process`), 'Publicações processadas')
    }
    setAssigning((current) => new Set([...current].filter((id) => id !== feed.id)))
  }

  const names = new Map(profiles.data?.map((p) => [p.id, p.name]))

  return (
    <>
      <PageHeader title="Feeds" subtitle="Assinaturas do FreshRSS e o perfil que interpreta cada uma.">
        <Button onClick={() => setEditing('new')} disabled={!feeds.data}>
          <Plus aria-hidden />
          Adicionar feed
        </Button>
      </PageHeader>

      {feeds.error && <Failure title="Não foi possível ler os feeds" message={feeds.error} retry={feeds.reload} />}
      {profiles.error && <Failure title="Não foi possível ler os perfis" message={profiles.error} retry={profiles.reload} />}
      {!feeds.data && !feeds.error && <Loading />}
      {feeds.data?.feeds.length === 0 && <Empty>Nenhum feed cadastrado.</Empty>}

      <ul className="grid gap-3">
        {feeds.data?.feeds.map((feed) => (
          <li key={feed.id}>
            <Card>
              <CardContent className="flex flex-col gap-3 md:flex-row md:items-center">
                <div className="min-w-0 flex-1">
                  <div className="flex flex-wrap items-center gap-2">
                    <h2 className="font-semibold break-words">{feed.title}</h2>
                    {feed.category && <Badge variant="secondary">{feed.category}</Badge>}
                  </div>
                  <p className="text-xs break-all text-muted-foreground">{feed.url}</p>
                </div>
                <NativeSelect
                  aria-label={`Perfil de ${feed.title}`}
                  className="w-full md:w-48"
                  value={feed.profile_id}
                  disabled={!profiles.data || assigning.has(feed.id)}
                  onChange={(e) => {
                    const profile = Number(e.target.value)
                    // Changing an existing association is confirmed first.
                    if (feed.profile_id) setChanging({ feed, profile })
                    else void assign(feed, profile)
                  }}
                >
                  <ProfileOptions profiles={profiles.data ?? []} />
                </NativeSelect>
                <div className="flex gap-2">
                  <Button asChild variant="outline" size="sm">
                    <Link to={`/feeds/${feed.id}`}>
                      <List aria-hidden />
                      Publicações
                    </Link>
                  </Button>
                  <Button variant="ghost" size="icon" aria-label={`Editar ${feed.title}`} onClick={() => setEditing(feed)}>
                    <Pencil />
                  </Button>
                  <Button variant="ghost" size="icon" aria-label={`Remover ${feed.title}`} onClick={() => setRemoving(feed)}>
                    <Trash2 />
                  </Button>
                </div>
              </CardContent>
            </Card>
          </li>
        ))}
      </ul>

      {editing && (
        <FeedDialog
          feed={editing}
          categories={feeds.data?.categories ?? []}
          profiles={profiles.data ?? []}
          onClose={() => setEditing(undefined)}
          onSaved={feeds.reload}
        />
      )}
      <Confirm
        open={!!removing}
        title="Remover assinatura?"
        description={`"${removing?.title}" deixa de ser coletado pelo FreshRSS. As fichas e os vínculos de torrents já criados são mantidos.`}
        action="Remover"
        onClose={() => setRemoving(undefined)}
        onConfirm={async () => {
          await act(() => request('DELETE', `/api/feeds/${removing!.id}`), 'Feed removido')
          await feeds.reload()
        }}
      />
      <Confirm
        open={!!changing}
        title="Trocar o perfil deste feed?"
        description={
          changing?.profile
            ? `As publicações passam a ser processadas por ${names.get(changing.profile)}. As fichas criadas pelo perfil anterior continuam nele.`
            : 'O feed deixa de ser processado. As fichas já criadas são mantidas.'
        }
        action="Trocar"
        onClose={() => setChanging(undefined)}
        onConfirm={() => assign(changing!.feed, changing!.profile)}
      />
    </>
  )
}
