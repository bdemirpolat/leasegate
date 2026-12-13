import { useQuery } from '@tanstack/react-query'
import { useRef } from 'react'
import { useChange } from './change'
import { api } from './client'
import type { Access, AgentMode, PolicyStep } from './policies'

export type RequestStatus =
  | 'pending'
  | 'approved'
  | 'active'
  | 'expired'
  | 'revoked'
  | 'rejected'
  | 'cancelled'
  | 'done'

export type Person = {
  id: string
  idp_id: string
  email: string
  name: string
  /** The name of the agent, when an agent of this person did it. */
  agent?: string
}

export type AccessRequest = {
  id: string
  requester: Person
  cluster_name: string
  policy_name: string
  resources: string[]
  access: Access
  mode?: AgentMode
  /** The one query a person asked to run. */
  query?: ExactQuery
  minutes: number
  reason: string
  status: RequestStatus
  steps: PolicyStep[]
  approvals: { by: Person; time: string; code_checked: boolean }[]
  created_at: string
  expires_at?: string
  end_note?: string
  can_approve: boolean
  can_cancel: boolean
  can_take: boolean
  can_new_password: boolean
  can_revoke: boolean
  /** Only for who asked: until when the result of the query is kept. */
  result_until?: string
  result_deleted?: boolean
  can_decide_queries?: boolean
  /** One request of an agent in query mode: what it read. */
  reading?: {
    documents: number
    max_documents: number
    bytes: number
    max_bytes: number
    agent_documents_24h: number
  }
}

export type Operation =
  'find' | 'count' | 'aggregate' | 'insertMany' | 'updateMany' | 'deleteMany'

export type ExactQuery = {
  operation: Operation
  database: string
  collection: string
  /** The arguments as JSON, for example {"filter":{}}. */
  text: string
}

/** The arguments of a query, sent with its operation and collection. */
export type QueryArgs = {
  operation: Operation
  database: string
  collection: string
  [argument: string]: unknown
}

export type CreateRequestInput = {
  policy_id: string
  reason: string
  /** Of a policy for one query. Else the three fields below. */
  query?: QueryArgs
  resources?: string[]
  access?: Access
  minutes?: number
}

/** The temporary user. The server sends it once and does not store the password. */
export type Credentials = {
  username: string
  password: string
  uri: string
  expires_at: string
}

/** mine: own requests; approve: waiting for the user; all: of managed clusters. */
export type RequestView = 'mine' | 'approve' | 'all'

export const requestKeys = {
  list: (view: RequestView) => ['requests', view] as const,
  detail: (id: string) => ['requests', 'detail', id] as const,
  result: (id: string) => ['requests', 'result', id] as const,
  queries: (id: string) => ['requests', 'queries', id] as const,
}

/** Other people approve and reject, so requests are loaded again often. */
const refetchInterval = 5000

export function useRequests(view: RequestView) {
  return useQuery({
    queryKey: requestKeys.list(view),
    queryFn: () => api.get<AccessRequest[]>(`/api/requests?view=${view}`),
    refetchInterval,
  })
}

export function useRequest(id: string) {
  return useQuery({
    queryKey: requestKeys.detail(id),
    queryFn: () => api.get<AccessRequest>(`/api/requests/${id}`),
    refetchInterval,
  })
}

export function useCreateRequest() {
  const sent = useRef({ body: '', key: '' })
  return useChange((input: CreateRequestInput) => {
    // The same request sent again keeps its key, so a lost answer makes no
    // second request. A changed one gets a new key.
    const body = JSON.stringify(input)
    if (sent.current.body !== body) {
      sent.current = { body, key: crypto.randomUUID() }
    }
    return api.post<AccessRequest>('/api/requests', input, {
      'Idempotency-Key': sent.current.key,
    })
  })
}

export function useApproveRequest(id: string) {
  return useChange((code: string) =>
    api.post(`/api/requests/${id}/approve`, { code }),
  )
}

export function useRejectRequest(id: string) {
  return useChange((reason: string) =>
    api.post(`/api/requests/${id}/reject`, { reason }),
  )
}

export function useCancelRequest(id: string) {
  return useChange(() => api.post(`/api/requests/${id}/cancel`))
}

export function useTakeAccess(id: string) {
  return useChange(() => api.post<Credentials>(`/api/requests/${id}/take`))
}

export function useNewPassword(id: string) {
  return useChange(() => api.post<Credentials>(`/api/requests/${id}/password`))
}

/** What the query returned, or why MongoDB refused it. */
export type RequestResult = {
  result?: { documents?: unknown[]; count: number; truncated?: boolean }
  error?: string
  expires_at: string
}

/** Kept for a short time, so it is not cached after the page is left. */
export function useRequestResult(id: string) {
  return useQuery({
    queryKey: requestKeys.result(id),
    queryFn: () => api.get<RequestResult>(`/api/requests/${id}/result`),
    gcTime: 0,
  })
}

export function useRevokeAccess(id: string) {
  return useChange(() => api.post(`/api/requests/${id}/revoke`))
}

/** A person, or their agent. */
export function personName({ agent, email }: Person) {
  return agent ? `Agent ${agent} of ${email}` : email
}

/** A query that leasegate ran. An agent's write waits as "pending" first. */
export type Query = {
  id: string
  time: string
  operation: string
  database: string
  collection: string
  text: string
  status: 'pending' | 'running' | 'done' | 'failed' | 'rejected'
  matched: number
  documents: number
  error?: string
  decided_by?: Person
}

export function useQueries(id: string) {
  return useQuery({
    queryKey: requestKeys.queries(id),
    queryFn: () => api.get<Query[]>(`/api/requests/${id}/queries`),
    refetchInterval,
  })
}

export function useApproveQuery(id: string) {
  return useChange(({ query, code }: { query: string; code: string }) =>
    api.post(`/api/requests/${id}/queries/${query}/approve`, { code }),
  )
}

export function useRejectQuery(id: string) {
  return useChange((query: string) =>
    api.post(`/api/requests/${id}/queries/${query}/reject`),
  )
}
