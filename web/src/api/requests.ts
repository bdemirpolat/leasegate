import { useQuery } from '@tanstack/react-query'
import { useChange } from './change'
import { api } from './client'
import type { Access, PolicyStep } from './policies'

export type RequestStatus =
  | 'pending'
  | 'approved'
  | 'active'
  | 'expired'
  | 'revoked'
  | 'rejected'
  | 'cancelled'

export type Person = { id: string; idp_id: string; email: string; name: string }

export type AccessRequest = {
  id: string
  requester: Person
  cluster_name: string
  policy_name: string
  resources: string[]
  access: Access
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
}

export type CreateRequestInput = {
  policy_id: string
  resources: string[]
  access: Access
  minutes: number
  reason: string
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

export function useRevokeAccess(id: string) {
  return useChange(() => api.post(`/api/requests/${id}/revoke`))
}
