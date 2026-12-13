import { useQuery } from '@tanstack/react-query'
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

export const notificationKeys = { all: ['notifications'] as const }

export function useNotifications() {
  return useQuery({
    queryKey: notificationKeys.all,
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
