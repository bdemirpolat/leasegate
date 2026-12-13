import { useQuery } from '@tanstack/react-query'
import { useChange } from './change'
import { api } from './client'

/** A managed MongoDB deployment. The UI calls it "database". */
export type Cluster = {
  id: string
  name: string
  allowed_idps: string[]
  managers: string[]
  /** An admin allowed a connection without TLS. */
  no_tls: boolean
  kind?: 'atlas'
  /** No temporary users, only approved queries. Always true on Atlas. */
  queries_only: boolean
  /** False for queries only without a write user. */
  can_write: boolean
  /** Fields that agents never read. */
  private_fields: PrivateFields[]
  /** "database.collection" or "database.*" that agents never approve. */
  sensitive: string[]
  /** Agents alone cannot complete an approval. */
  require_person: boolean
}

/** The private fields of one "database.collection". */
export type PrivateFields = { collection: string; fields: string[] }

/** An empty uri keeps the stored one. */
export type SaveClusterInput = Omit<
  Cluster,
  'no_tls' | 'can_write' | 'private_fields' | 'sensitive' | 'require_person'
> & {
  uri: string
  /** Queries only, optional: the user that can write. */
  write_uri?: string
  /** By default leasegate changes the password of the uri to a random one. */
  keep_password: boolean
  allow_no_tls: boolean
}

export type CheckStep = { name: string; error?: string }

/** The cluster is saved only when every step passed. */
export type SaveClusterResult = { saved: boolean; steps: CheckStep[] }

export const clusterKeys = { all: ['clusters'] as const }

/** The clusters the user manages. Empty for people who manage none. */
export function useClusters() {
  return useQuery({
    queryKey: clusterKeys.all,
    queryFn: () => api.get<Cluster[]>('/api/clusters'),
  })
}

export function useSaveCluster(adding: boolean) {
  return useChange(({ id, ...rest }: SaveClusterInput) =>
    adding
      ? api.post<SaveClusterResult>('/api/clusters', { id, ...rest })
      : api.put<SaveClusterResult>(`/api/clusters/${id}`, rest),
  )
}

export function useSavePrivateFields(id: string) {
  return useChange((private_fields: PrivateFields[]) =>
    api.put(`/api/clusters/${id}/private-fields`, { private_fields }),
  )
}

export function useSaveAgentGuards(id: string) {
  return useChange((guards: Pick<Cluster, 'sensitive' | 'require_person'>) =>
    api.put(`/api/clusters/${id}/agent-guards`, guards),
  )
}
