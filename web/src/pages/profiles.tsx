import { Pencil, Plus } from 'lucide-react'
import { type FormEvent, useRef, useState } from 'react'
import { Link } from 'react-router'
import { Checkbox } from '@/components/ui/checkbox'
import { allSources, sourceLabel, type TorrentSource } from '@/lib/sources'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { act, Failure, Field, Loading, PageHeader } from '@/components/common'
import { request, type Interpreter, type Profile } from '@/lib/api'
import { fieldLabel } from '@/lib/format'
import { profileHref } from '@/lib/home'
import { useLoad } from '@/lib/use-load'

const splitList = (value: string) => value.split(',').map((v) => v.trim()).filter(Boolean)

function ProfileDialog({
  profile,
  interpreters,
  onClose,
  onSaved,
}: {
  profile: Profile | 'new'
  interpreters: Interpreter[]
  onClose: () => void
  onSaved: () => Promise<unknown>
}) {
  const current = profile === 'new' ? undefined : profile
  const [name, setName] = useState(current?.name ?? '')
  const [kind, setKind] = useState(current?.kind ?? interpreters[0]?.kind ?? '')
  const [platform, setPlatform] = useState(current?.config.default_platform ?? '')
  const [category, setCategory] = useState(current?.config.torrent_category ?? '')
  const [sources, setSources] = useState<TorrentSource[]>(current?.config.torrent_sources ?? allSources)
  const [tags, setTags] = useState(current?.config.torrent_tags?.join(', ') ?? '')
  const [aliases, setAliases] = useState<Record<string, string>>(
    Object.fromEntries(Object.entries(current?.config.label_aliases ?? {}).map(([field, names]) => [field, names.join(', ')])),
  )
  const fields = interpreters.find((i) => i.kind === kind)?.fields ?? []
  const [busy, setBusy] = useState(false)
  // Set before the next render, so a double click cannot save twice.
  const saving = useRef(false)

  async function submit(event: FormEvent) {
    event.preventDefault()
    const labels = Object.fromEntries(
      Object.entries(aliases)
        .map(([field, value]) => [field, splitList(value)] as const)
        .filter(([, names]) => names.length),
    )
    const body = {
      name,
      kind,
      config: { ...current?.config, torrent_sources: sources, default_platform: platform.trim(), torrent_category: category.trim(), torrent_tags: splitList(tags), label_aliases: labels },
    }
    if (saving.current) return
    saving.current = true
    setBusy(true)
    const ok = await act(
      () => (current ? request('PATCH', `/api/profiles/${current.id}`, body) : request('POST', '/api/profiles', body)),
      'Perfil salvo',
    )
    if (ok) {
      await onSaved()
      onClose()
      return
    }
    saving.current = false
    setBusy(false)
  }

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-h-[90svh] overflow-y-auto">
        <DialogHeader>
          <DialogTitle>{current ? 'Editar perfil' : 'Novo perfil'}</DialogTitle>
          <DialogDescription>Um perfil define como as publicações são interpretadas e exibidas.</DialogDescription>
        </DialogHeader>
        <form className="grid gap-4" onSubmit={submit}>
          <Field label="Nome" htmlFor="profile-name">
            <Input id="profile-name" required maxLength={80} value={name} onChange={(e) => setName(e.target.value)} />
          </Field>
          <Field label="Tipo de conteúdo" htmlFor="profile-kind">
            <NativeSelect id="profile-kind" className="w-full" value={kind} disabled={!!current} onChange={(e) => setKind(e.target.value)}>
              {interpreters.map((i) => (
                <NativeSelectOption key={i.kind} value={i.kind}>
                  {i.label}
                </NativeSelectOption>
              ))}
            </NativeSelect>
          </Field>
          <Field label="Plataforma padrão" htmlFor="profile-platform" hint="Usada quando a publicação não informa a plataforma.">
            <Input id="profile-platform" value={platform} onChange={(e) => setPlatform(e.target.value)} />
          </Field>
          <Field
            label="Categoria no Gardarr"
            htmlFor="profile-category"
            hint="Vem preenchida ao adicionar um torrent. Se o worker ou o Gardarr já tiver a categoria com outras maiúsculas e minúsculas, essa grafia é mantida."
          >
            <Input id="profile-category" value={category} onChange={(e) => setCategory(e.target.value)} />
          </Field>
          <fieldset className="grid gap-2">
            <legend className="mb-2 text-sm font-medium">Origens de torrent</legend>
            {allSources.map((source) => (
              <label key={source} className="flex items-center gap-2 text-sm">
                <Checkbox checked={sources.includes(source)} onCheckedChange={(checked) => setSources((old) => checked ? [...old, source] : old.filter((item) => item !== source))} />
                {sourceLabel[source]}
              </label>
            ))}
            {sources.length === 0 && <p className="text-sm text-destructive">Escolha ao menos uma origem.</p>}
          </fieldset>
          <Field label="Etiquetas sugeridas" htmlFor="profile-tags" hint="Separadas por vírgula.">
            <Input id="profile-tags" value={tags} onChange={(e) => setTags(e.target.value)} />
          </Field>
          <details className="rounded-lg border p-3">
            <summary className="cursor-pointer text-sm font-medium">Rótulos alternativos das fontes</summary>
            <p className="my-2 text-xs text-muted-foreground">Nomes de campos que suas fontes usam, separados por vírgula.</p>
            <div className="grid gap-3">
              {fields.map((field) => (
                <Field key={field} label={fieldLabel(field)} htmlFor={`alias-${field}`}>
                  <Input id={`alias-${field}`} value={aliases[field] ?? ''} onChange={(e) => setAliases({ ...aliases, [field]: e.target.value })} />
                </Field>
              ))}
            </div>
          </details>
          <DialogFooter>
            <Button type="submit" disabled={busy || sources.length === 0}>
              {busy ? 'Salvando…' : 'Salvar'}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

export function ProfilesPage() {
  const profiles = useLoad<Profile[]>('/api/profiles')
  const interpreters = useLoad<Interpreter[]>('/api/interpreters')
  const [editing, setEditing] = useState<Profile | 'new'>()
  return (
    <>
      <PageHeader title="Perfis" subtitle="Configurações reutilizáveis por tipo de conteúdo.">
        <Button onClick={() => setEditing('new')} disabled={!interpreters.data}>
          <Plus aria-hidden />
          Novo perfil
        </Button>
      </PageHeader>
      {profiles.error && <Failure title="Não foi possível ler os perfis" message={profiles.error} retry={profiles.reload} />}
      {interpreters.error && (
        <Failure title="Não foi possível ler os tipos de conteúdo" message={interpreters.error} retry={interpreters.reload} />
      )}
      {!profiles.data && !profiles.error && <Loading />}
      <ul className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
        {profiles.data?.map((profile) => (
          <li key={profile.id}>
            <Card className="h-full">
              <CardHeader>
                <CardTitle className="text-xl">{profile.name}</CardTitle>
                <CardDescription>
                  {interpreters.data?.find((i) => i.kind === profile.kind)?.label ?? profile.kind}
                </CardDescription>
              </CardHeader>
              <CardContent className="mt-auto grid gap-3">
                <p className="text-sm text-muted-foreground">
                  {profile.feeds} {profile.feeds === 1 ? 'feed' : 'feeds'} · {profile.games} {profile.games === 1 ? 'ficha' : 'fichas'}
                </p>
                <div className="flex gap-2">
                  <Button asChild className="flex-1">
                    <Link to={profileHref(profile.slug)}>Ver fichas</Link>
                  </Button>
                  <Button variant="outline" size="icon" aria-label={`Editar ${profile.name}`} onClick={() => setEditing(profile)} disabled={!interpreters.data}>
                    <Pencil />
                  </Button>
                </div>
              </CardContent>
            </Card>
          </li>
        ))}
      </ul>
      {editing && (
        <ProfileDialog profile={editing} interpreters={interpreters.data ?? []} onClose={() => setEditing(undefined)} onSaved={profiles.reload} />
      )}
    </>
  )
}
