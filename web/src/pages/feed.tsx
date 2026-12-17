import { ExternalLink, RefreshCw } from 'lucide-react'
import { useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router'
import { toast } from 'sonner'
import { AddTorrentShortcut } from '@/components/add-torrent'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { act, Empty, Failure, Loading, PageHeader, Picture } from '@/components/common'
import { request, type FeedItem, type FeedItems, type SyncResult, type Profile } from '@/lib/api'
import { fieldList, formatDate } from '@/lib/format'
import { useLoad } from '@/lib/use-load'

function Status({ item }: { item: FeedItem }) {
  if (!item.parsed) return <Badge variant="outline">Não processada</Badge>
  if (item.parsed.status === 'complete') return <Badge>Completa</Badge>
  if (item.parsed.status === 'partial') return <Badge variant="secondary">Dados incompletos</Badge>
  return <Badge variant="outline">Não reconhecida</Badge>
}

export function FeedPage() {
  const { id } = useParams()
  const [pages, setPages] = useState<string[]>([''])
  const continuation = pages[pages.length - 1]
  const path = `/api/feeds/${id}/items${continuation ? `?continuation=${continuation}` : ''}`
  const { data, error, reload } = useLoad<FeedItems>(path)
  const profiles = useLoad<Profile[]>('/api/profiles')
  const [busy, setBusy] = useState(false)
  const navigate = useNavigate()

  async function process() {
    setBusy(true)
    await act(async () => {
      const result = await request<SyncResult>('POST', `/api/feeds/${id}/process`)
      toast.success(`${result.read} lidas, ${result.new} novas, ${result.updated} atualizadas, ${result.unrecognized} não reconhecidas`)
    })
    await reload()
    setBusy(false)
  }

  return (
    <>
      <PageHeader title={data?.feed.title ?? 'Publicações'} subtitle={data?.feed.url}>
        {!!data?.feed.profile_id && (
          <Button onClick={process} disabled={busy}>
            <RefreshCw className={busy ? 'animate-spin' : ''} aria-hidden />
            Processar publicações
          </Button>
        )}
      </PageHeader>
      {error && <Failure title="Não foi possível ler as publicações" message={error} retry={reload} />}
      {!data && !error && <Loading />}
      {data && !data.feed.profile_id && (
        <p className="mb-4 text-sm text-muted-foreground">
          Este feed não tem perfil. <Link className="text-primary underline" to="/feeds">Associe um perfil</Link> para gerar fichas.
        </p>
      )}
      {data?.items.length === 0 && <Empty>Nenhuma publicação coletada ainda.</Empty>}
      <ul className="grid gap-2">
        {data?.items.map((item) => (
          <li key={item.id}>
            <Card>
              <CardContent className="grid grid-cols-[auto_minmax(0,1fr)] items-start gap-x-3 gap-y-2 sm:grid-cols-[auto_minmax(0,1fr)_auto] sm:items-center">
                <Picture src={item.thumbnail} alt="" className="row-span-2 aspect-[3/4] w-12 rounded-md sm:row-span-1 sm:w-16" />
                <div>
                  <h2 className="font-medium [overflow-wrap:anywhere]">{item.title}</h2>
                  <p className="text-xs text-muted-foreground">
                    {formatDate(item.published)}
                    {item.parsed?.status === 'partial' && ` · falta ${fieldList(item.parsed.missing)}`}
                  </p>
                </div>
                <div className="col-start-2 flex flex-wrap items-center gap-2 sm:col-start-auto">
                  {!!data.feed.profile_id && <Status item={item} />}
                  {item.url && (
                    <Button asChild variant="ghost" size="sm">
                      <a href={item.url} target="_blank" rel="noopener noreferrer">
                        <ExternalLink aria-hidden />
                        Original
                      </a>
                    </Button>
                  )}
                  {item.game_id ? (
                    <>
                    <AddTorrentShortcut gameId={item.game_id} title={item.title} profile={profiles.data?.find((p) => p.id === data.feed.profile_id)} editions={item.editions} magnetEditions={item.magnet_editions} hint={item.edition_id} onDone={reload} />
                    <Button asChild variant="outline" size="sm">
                      <Link to={`/jogos/${item.game_id}`}>Abrir ficha</Link>
                    </Button>
                    </>
                  ) : (
                    item.parsed && (
                      <Button
                        variant="outline"
                        size="sm"
                        onClick={() =>
                          act(async () => {
                            const created = await request<{ game_id: number }>('POST', `/api/feeds/${id}/pages`, { publication_id: item.publication_id })
                            navigate(`/jogos/${created.game_id}`)
                          })
                        }
                      >
                        Criar ficha
                      </Button>
                    )
                  )}
                </div>
              </CardContent>
            </Card>
          </li>
        ))}
      </ul>
      <div className="mt-4 flex justify-between">
        <Button variant="outline" disabled={pages.length === 1} onClick={() => setPages(pages.slice(0, -1))}>
          Mais recentes
        </Button>
        <Button variant="outline" disabled={!data?.continuation} onClick={() => setPages([...pages, data!.continuation])}>
          Mais antigas
        </Button>
      </div>
    </>
  )
}
