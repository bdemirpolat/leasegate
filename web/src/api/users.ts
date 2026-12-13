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

export function useInviteUser() {
  return useChange((input: { email: string; name: string }) =>
    api.post<Invite>('/api/users', input),
  )
}

export function useSetAdmin(id: string) {
  return useChange((is_admin: boolean) =>
    api.put(`/api/users/${id}/admin`, { is_admin }),
  )
}

export function useResetAuthenticator(id: string) {
  return useChange(() => api.delete(`/api/users/${id}/authenticator`))
}

export function useResetLogin(id: string) {
  return useChange(() => api.post<Invite>(`/api/users/${id}/invite`))
}

export function useSetUserEnabled(id: string) {
  return useChange((enabled: boolean) =>
    api.put(`/api/users/${id}/enabled`, { enabled }),
  )
}
