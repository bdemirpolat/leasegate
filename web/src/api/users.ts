import { useQuery } from '@tanstack/react-query'
import type { Me } from './auth'
import { useChange } from './change'
import { api } from './client'

export type User = Me & {
  has_authenticator: boolean
  /** Password accounts only: turned off, or no password yet. */
  off: boolean
  invited: boolean
}

/** A one-time link to set a password, shown once. */
export type Invite = { link: string; expires_at: string }

export const userKeys = { all: ['users'] as const }

export function useUsers() {
  return useQuery({
    queryKey: userKeys.all,
    queryFn: () => api.get<User[]>('/api/users'),
  })
}

export function useSetAdmin() {
  return useChange(({ id, is_admin }: { id: string; is_admin: boolean }) =>
    api.put(`/api/users/${id}/admin`, { is_admin }),
  )
}

export function useResetAuthenticator() {
  return useChange((id: string) => api.delete(`/api/users/${id}/authenticator`))
}

export function useInviteUser() {
  return useChange((input: { email: string; name: string }) =>
    api.post<Invite>('/api/users', input),
  )
}

export function useResetLogin() {
  return useChange((id: string) => api.post<Invite>(`/api/users/${id}/invite`))
}

export function useSetUserEnabled() {
  return useChange(({ id, enabled }: { id: string; enabled: boolean }) =>
    api.put(`/api/users/${id}/enabled`, { enabled }),
  )
}
