import { useQuery } from '@tanstack/react-query'
import type { Me } from './auth'
import { useChange } from './change'
import { api } from './client'

export type User = Me & { has_authenticator: boolean }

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
