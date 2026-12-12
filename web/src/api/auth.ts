import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError, api } from './client'

/**
 * A page link, not an API call: the server redirects to the identity provider,
 * and after the login to `next`, a path in this app.
 */
export const loginURL = (idpID: string, next = '/') =>
  `/api/auth/login/${idpID}` +
  (next === '/' ? '' : `?next=${encodeURIComponent(next)}`)

export type Me = {
  id: string
  email: string
  name: string
  is_admin: boolean
  idp_id: string
}

export const authKeys = {
  me: ['me'] as const,
}

/** The logged-in user, or null when nobody is logged in. */
export function useMe() {
  return useQuery({
    queryKey: authKeys.me,
    queryFn: async () => {
      try {
        return await api.get<Me>('/api/me')
      } catch (err) {
        if (err instanceof ApiError && err.status === 401) return null
        throw err
      }
    },
  })
}

export function useLogout() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: () => api.post('/api/auth/logout'),
    onSuccess: () => qc.setQueryData(authKeys.me, null),
  })
}
