import { useQuery } from '@tanstack/react-query'
import { useChange } from './change'
import { api } from './client'

export type Group = {
  id: string
  name: string
  idp_id: string
  /** User IDs, only of people who have logged in once. */
  members: string[]
}

export const LOCAL = 'local'

export const groupKeys = {
  all: ['groups'] as const,
  labels: ['group-labels'] as const,
}

export function useGroups() {
  return useQuery({
    queryKey: groupKeys.all,
    queryFn: () => api.get<Group[]>('/api/groups'),
  })
}

/**
 * The readable name of a group ID. Synced groups have the ID of the identity
 * provider, the others are readable as they are.
 */
export function useGroupLabel() {
  const { data } = useQuery({
    queryKey: groupKeys.labels,
    queryFn: () => api.get<Record<string, string>>('/api/group-labels'),
  })
  return (id: string) => data?.[id] ?? id
}

/** "A or B": one person of one of these groups is enough. */
export function anyGroup(ids: string[], label: (id: string) => string) {
  return ids.map(label).join(' or ')
}

/** Explains the labels of groupOptions. */
export const groupHint =
  'Groups that start with local/ were made in leasegate. The others come from your identity provider.'

/** The groups that can be used for a database: of its IdPs, and local ones. */
export function groupOptions(
  groups: Group[] | undefined,
  allowedIdPs: string[],
  label: (id: string) => string,
) {
  return (groups ?? [])
    .filter((g) => g.idp_id === LOCAL || allowedIdPs.includes(g.idp_id))
    .map((g) => ({ value: g.id, label: label(g.id) }))
}

export function useSaveLocalGroup() {
  return useChange(({ name, members }: { name: string; members: string[] }) =>
    api.put(`/api/groups/local/${encodeURIComponent(name)}`, { members }),
  )
}
