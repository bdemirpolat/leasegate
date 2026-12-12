import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { useChange } from './change'
import { api } from './client'

export type Notification = {
  id: string
  /** Missing when it is about the own account, not a request. */
  request_id?: string
  text: string
  read: boolean
  created_at: string
}

export type NewAuthenticator = { secret: string; uri: string }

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

export const meKeys = {
  notifications: ['notifications'] as const,
  authenticator: ['authenticator'] as const,
  audit: ['audit'] as const,
}

export function useNotifications() {
  return useQuery({
    queryKey: meKeys.notifications,
    queryFn: () => api.get<Notification[]>('/api/notifications'),
    refetchInterval: 10_000,
  })
}

/** Marks one notification as read, or all of them without an ID. */
export function useReadNotifications() {
  return useChange((id: string | undefined) =>
    api.post(
      id === undefined
        ? '/api/notifications/read'
        : `/api/notifications/${id}/read`,
    ),
  )
}

export function useAuthenticator() {
  return useQuery({
    queryKey: meKeys.authenticator,
    queryFn: () => api.get<{ connected: boolean }>('/api/me/authenticator'),
  })
}

/** Makes a new key. The code of the old app is needed when one is connected. */
export function useStartAuthenticator() {
  return useChange((code: string) =>
    api.post<NewAuthenticator>('/api/me/authenticator', { code }),
  )
}

export function useConfirmAuthenticator() {
  return useChange((code: string) =>
    api.post('/api/me/authenticator/confirm', { code }),
  )
}

const auditPage = 100 // events per page, as in internal/service/audit.go

export function useAudit() {
  return useInfiniteQuery({
    queryKey: meKeys.audit,
    queryFn: ({ pageParam }) =>
      api.get<AuditEvent[]>(`/api/audit?before=${pageParam}`),
    initialPageParam: '',
    getNextPageParam: (last) =>
      last.length < auditPage ? undefined : last.at(-1)?.id,
  })
}
