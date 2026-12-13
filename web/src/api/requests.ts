import { useQuery } from '@tanstack/react-query'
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
  can_run: boolean
  can_decide_queries?: boolean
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
  return useChange(
    ({
      input,
      idempotencyKey,
    }: {
      input: CreateRequestInput
      idempotencyKey: string
    }) =>
      api.post<AccessRequest>('/api/requests', input, {
        'Idempotency-Key': idempotencyKey,
      }),
  )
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

/** The result comes once: the server does not save it. */
export type RunResult = Query & {
  result?: { documents?: unknown[]; count: number; truncated?: boolean }
}

export function useRunRequest(id: string) {
  return useChange(() => api.post<RunResult>(`/api/requests/${id}/run`))
}

export function useRevokeAccess(id: string) {
  return useChange(() => api.post(`/api/requests/${id}/revoke`))
}

/** A person, or their agent. */
export function personName({ agent, email }: Person) {
  return agent ? `Agent ${agent} of ${email}` : email
}

/** A query of an agent. A write waits as "pending" until a person decides. */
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
    queryKey: ['requests', 'queries', id],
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
