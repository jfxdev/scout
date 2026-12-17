import { useState } from 'react'
import { useSearchParams } from 'react-router'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { Empty, Failure, Loading, PageHeader } from '@/components/common'
import { TorrentCard } from '@/components/torrent-row'
import type { Overview, Profile } from '@/lib/api'
import { stateLabel } from '@/lib/format'
import { rows } from '@/lib/rows'
import { useLoad } from '@/lib/use-load'

export function TorrentsPage() {
  const [params] = useSearchParams()
  const overview = useLoad<Overview>('/api/torrents', 5000)
  const profiles = useLoad<Profile[]>('/api/profiles')
  const [profile, setProfile] = useState(params.get('perfil') ?? '')
  const [worker, setWorker] = useState('')
  const [state, setState] = useState('')

  const all = overview.data ? rows(overview.data) : []
  const visible = all.filter(
    (row) =>
      (!profile || row.links.some((l) => String(l.profile_id) === profile)) &&
      (!worker || row.workerId === worker) &&
      (!state || stateLabel(row.state) === state),
  )
  const workers = new Map(all.map((row) => [row.workerId, row.workerName || row.workerId]))
  for (const w of overview.data?.workers ?? []) workers.set(w.id, w.name)
  // A filter in use stays listed after its last torrent changes, so it remains visible.
  if (worker && !workers.has(worker)) workers.set(worker, worker)
  const states = [...new Set([...all.map((row) => stateLabel(row.state)), ...(state ? [state] : [])])].sort()

  return (
    <>
      <PageHeader title="Torrents" subtitle="Instâncias no Gardarr e as fichas às quais estão vinculadas." />
      {overview.error && <Failure title="Não foi possível ler os torrents" message={overview.error} retry={overview.reload} />}
      {profiles.error && <Failure title="Não foi possível ler os perfis" message={profiles.error} retry={profiles.reload} />}
      {!overview.data && !overview.error && <Loading />}
      {overview.data && !overview.data.available && (
        <Failure
          title="Gardarr indisponível"
          message={`${overview.data.error}. A lista mostra apenas os vínculos guardados; isso não significa que os torrents não existam.`}
          retry={overview.reload}
        />
      )}
      {!!overview.data?.unavailable_workers.length && (
        <Failure
          title="Há workers sem resposta"
          message={`Não foi possível listar: ${overview.data.unavailable_workers.map((id) => workers.get(id) ?? id).join(', ')}.`}
        />
      )}
      <div className="mb-4 grid gap-2 sm:grid-cols-3">
        <NativeSelect aria-label="Filtrar por perfil" className="w-full" value={profile} onChange={(e) => setProfile(e.target.value)}>
          <NativeSelectOption value="">Todos os perfis</NativeSelectOption>
          {profiles.data?.map((p) => (
            <NativeSelectOption key={p.id} value={p.id}>{p.name}</NativeSelectOption>
          ))}
        </NativeSelect>
        <NativeSelect aria-label="Filtrar por worker" className="w-full" value={worker} onChange={(e) => setWorker(e.target.value)}>
          <NativeSelectOption value="">Todos os workers</NativeSelectOption>
          {[...workers].map(([id, name]) => (
            <NativeSelectOption key={id} value={id}>{name}</NativeSelectOption>
          ))}
        </NativeSelect>
        <NativeSelect aria-label="Filtrar por estado" className="w-full" value={state} onChange={(e) => setState(e.target.value)}>
          <NativeSelectOption value="">Todos os estados</NativeSelectOption>
          {states.map((s) => (
            <NativeSelectOption key={s} value={s}>{s}</NativeSelectOption>
          ))}
        </NativeSelect>
      </div>
      {overview.data?.available && visible.length === 0 && <Empty>Nenhum torrent com esses filtros.</Empty>}
      <ul className="grid gap-3 lg:grid-cols-2">
        {visible.map((row) => (
          <li key={row.key}>
            <TorrentCard name={row.name} workerName={row.workerName} torrent={row.torrent} link={row.links[0]} games={row.links} onDone={overview.reload} />
          </li>
        ))}
      </ul>
    </>
  )
}
