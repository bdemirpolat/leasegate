import { useInfiniteQuery } from '@tanstack/react-query'
import { api } from './client'

export type AuditEvent = {
  id: string
  time: string
  actor: string
  actor_name: string
  action: string
  target: string
  cluster_id: string
  details: string
}

export const auditKeys = { all: ['audit'] as const }

const auditPage = 100 // events per page, as in internal/service/audit.go

export function useAudit() {
  return useInfiniteQuery({
    queryKey: auditKeys.all,
    queryFn: ({ pageParam }) =>
      api.get<AuditEvent[]>(`/api/audit?before=${pageParam}`),
    initialPageParam: '',
    getNextPageParam: (last) =>
      last.length < auditPage ? undefined : last.at(-1)?.id,
  })
}
