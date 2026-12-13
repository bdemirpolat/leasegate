import { useQuery } from '@tanstack/react-query'
import { useChange } from './change'
import { api } from './client'

/** An enabled identity provider: one login button. */
export type LoginOption = { id: string; name: string }

export type SetupStatus = {
  completed: boolean
  idps: LoginOption[]
  /** Shows the email and password form. */
  password_login: boolean
  /** This + an IdP ID is the redirect URI of that IdP. */
  redirect_base: string
}

export const setupKeys = {
  status: ['setup'] as const,
}

export function useSetupStatus() {
  return useQuery({
    queryKey: setupKeys.status,
    queryFn: () => api.get<SetupStatus>('/api/setup'),
  })
}

/** An empty client_id keeps the old one. */
export type RepairIdPInput = {
  token: string
  idp_id: string
  client_id: string
  client_secret: string
}

/** Changes the client of an IdP with a repair token from the server. */
export function useRepairIdP() {
  return useChange((input: RepairIdPInput) => api.post('/api/repair', input))
}

export function useVerifySetupToken() {
  return useChange((token: string) => api.post('/api/setup/verify', { token }))
}
