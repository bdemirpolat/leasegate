import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { setTimeZone } from '../lib/time'
import { useChange } from './change'
import { ApiError, api } from './client'
import type { NewAuthenticator } from './authenticator'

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
  /** In /api/me and the user list: decides who sees the history. */
  is_owner?: boolean
  /** Only in the answer of /api/me. */
  can_see_history?: boolean
  /** Only in the answer of /api/me: the zone times are shown in. */
  time_zone?: string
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
        const me = await api.get<Me>('/api/me')
        setTimeZone(me.time_zone ?? 'UTC')
        return me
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

export type PasswordLoginInput = {
  email: string
  password: string
  code: string
}

/** A token in `enroll` means: set a new password and connect an app first. */
export function usePasswordLogin() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (input: PasswordLoginInput) =>
      api.post<{ enroll: string }>('/api/auth/password', input),
    onSuccess: ({ enroll }) =>
      enroll ? undefined : qc.invalidateQueries({ queryKey: authKeys.me }),
  })
}

export type Enrollment = NewAuthenticator & { email: string }

export function useOpenInvite() {
  return useMutation({
    mutationFn: (token: string) =>
      api.post<Enrollment>('/api/auth/invite', { token }),
  })
}

export function useAcceptInvite() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (input: { token: string; password: string; code: string }) =>
      api.post('/api/auth/invite/accept', input),
    onSuccess: () => qc.invalidateQueries({ queryKey: authKeys.me }),
  })
}

export function useChangePassword() {
  return useChange((input: { old_password: string; new_password: string }) =>
    api.put('/api/me/password', input),
  )
}
