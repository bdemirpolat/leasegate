import { useQuery } from '@tanstack/react-query'
import { useChange } from './change'
import { api } from './client'

export type NewAuthenticator = { secret: string; uri: string }

export const authenticatorKeys = { all: ['authenticator'] as const }

export function useAuthenticator() {
  return useQuery({
    queryKey: authenticatorKeys.all,
    queryFn: () => api.get<{ connected: boolean }>('/api/me/authenticator'),
  })
}

/** Makes a new key. The code of the old app is needed when one is connected. */
export function useStartAuthenticator() {
  return useChange((code: string) =>
    api.post<NewAuthenticator>('/api/me/authenticator', { code }),
  )
}

export function useConfirmAuthenticator() {
  return useChange((code: string) =>
    api.post('/api/me/authenticator/confirm', { code }),
  )
}
