import type { Edition, LinkStatus } from './api'

export function formatBytes(bytes: number) {
  if (!bytes) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  const power = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1)
  const value = bytes / 1024 ** power
  return `${value.toLocaleString('pt-BR', { maximumFractionDigits: power > 1 ? 1 : 0 })} ${units[power]}`
}

export function formatDate(value: string | null | undefined) {
  if (!value) return 'sem data'
  return new Date(value).toLocaleDateString('pt-BR', { day: '2-digit', month: 'short', year: 'numeric' })
}

const states: Record<string, string> = {
  DOWNLOADING: 'Baixando',
  FORCED_DOWNLOAD: 'Baixando (forçado)',
  STALLED_DOWNLOAD: 'Aguardando pares',
  QUEUED_DOWNLOAD: 'Na fila',
  METADATA_DOWNLOAD: 'Obtendo metadados',
  FORCED_METADATA_DOWNLOAD: 'Obtendo metadados',
  PAUSED_DOWNLOAD: 'Pausado',
  STOPPED_DOWNLOAD: 'Pausado',
  UPLOADING: 'Semeando',
  FORCED_UPLOAD: 'Semeando (forçado)',
  STALLED_UPLOAD: 'Concluído, sem pares',
  QUEUED_UPLOAD: 'Semeadura na fila',
  PAUSED_UPLOAD: 'Concluído, pausado',
  STOPPED_UPLOAD: 'Concluído, pausado',
  CHECKING_DOWNLOAD: 'Verificando',
  CHECKING_UPLOAD: 'Verificando',
  CHECKING_RESUME_DATA: 'Verificando',
  ALLOCATING: 'Alocando',
  MOVING: 'Movendo',
  ERROR: 'Erro',
  MISSING_FILES: 'Arquivos ausentes',
  UNKNOWN: 'Desconhecido',
}

export const stateLabel = (state: string) => states[state] ?? (state || 'Sem estado')

export const isPaused = (state: string) => state.startsWith('PAUSED_') || state.startsWith('STOPPED_')

export const linkStatusLabel: Record<LinkStatus, string> = {
  observed: 'Acompanhando',
  missing: 'Não encontrado no worker',
  worker_unavailable: 'Worker indisponível',
  worker_removed: 'Worker removido do Gardarr',
  unknown: 'Gardarr indisponível',
}

const fields: Record<string, string> = {
  title: 'título',
  cover: 'capa',
  description: 'descrição',
  platform: 'plataforma',
  genre: 'gênero',
  version: 'versão',
  size: 'tamanho',
  developer: 'desenvolvedor',
  year: 'ano',
}

export const fieldLabel = (field: string) => fields[field] ?? field
export const fieldList = (names: string[]) => names.map(fieldLabel).join(', ')

export const editionName = (edition: Edition) =>
  [edition.platform || 'Plataforma não informada', edition.version ? `versão ${edition.version}` : 'versão não informada', edition.size]
    .filter(Boolean)
    .join(' · ')
