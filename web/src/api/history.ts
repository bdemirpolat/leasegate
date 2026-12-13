import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { useChange } from './change'
import { api } from './client'
import type { AccessRequest, Person, Query } from './requests'

/** A query leasegate ran or was asked to run. Never what it returned. */
export type HistoryQuery = Query & {
  request_id: string
  requester: Person
  cluster_name: string
  reason: string
  approvals: AccessRequest['approvals']
}

/** Who sees the history, besides admins. */
export type HistoryViewers = { groups: string[]; users: string[] }

export const historyKeys = {
  queries: ['history', 'queries'] as const,
  requests: ['history', 'requests'] as const,
  viewers: ['history', 'viewers'] as const,
}

const historyPage = 100 // entries per page, as in internal/service/history.go

function useHistory<T extends { id: string }>(
  key: readonly string[],
  path: string,
) {
  return useInfiniteQuery({
    queryKey: key,
    queryFn: ({ pageParam }) => api.get<T[]>(`${path}?before=${pageParam}`),
    initialPageParam: '',
    getNextPageParam: (last) =>
      last.length < historyPage ? undefined : last.at(-1)?.id,
  })
}

export const useHistoryQueries = () =>
  useHistory<HistoryQuery>(historyKeys.queries, '/api/history/queries')

export const useHistoryRequests = () =>
  useHistory<AccessRequest>(historyKeys.requests, '/api/history/requests')

export function useHistoryViewers() {
  return useQuery({
    queryKey: historyKeys.viewers,
    queryFn: () => api.get<HistoryViewers>('/api/settings/history'),
  })
}

export function useSaveHistoryViewers() {
  return useChange((input: HistoryViewers) =>
    api.put('/api/settings/history', input),
  )
}

/** Hands the owner role to another admin. */
export function useSaveOwner() {
  return useChange((user_id: string) =>
    api.put('/api/settings/owner', { user_id }),
  )
}

/** One person or agent and one resource they had access to. */
export type ActivityAccess = {
  who: Person
  cluster_name: string
  /** "db.collection" or "db.*". */
  resource: string
  write: boolean
  requests: number
  queries: number
}

export type ActivityHour = { start: string; requests: number; queries: number }

export type ActivityDecision = {
  id: string
  time: string
  /** Names the agent, when one decided. */
  by: string
  rejected: boolean
  request_id: string
  requester: Person
  cluster_name: string
  resources: string[]
  access: AccessRequest['access']
}

/** The last 24 hours. */
export type Activity = {
  access: ActivityAccess[]
  /** There is more access than shown. */
  truncated: boolean
  hours: ActivityHour[]
  approved: number
  rejected: number
  decisions: ActivityDecision[]
}

export function useActivity() {
  return useQuery({
    queryKey: ['history', 'activity'],
    queryFn: () => api.get<Activity>('/api/history/activity'),
    refetchInterval: 60_000,
  })
}
