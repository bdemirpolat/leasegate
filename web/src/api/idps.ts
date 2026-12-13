import { useQuery } from '@tanstack/react-query'
import { useChange } from './change'
import { api } from './client'

export type IdPKind = 'entra' | 'google' | 'oidc'

export const idpKindLabels: Record<IdPKind, string> = {
  entra: 'Microsoft Entra ID',
  google: 'Google Workspace',
  oidc: 'Other OpenID Connect provider',
}

export type IdP = {
  id: string
  name: string
  /** 'password' is the built-in one, set on the server. */
  kind: IdPKind | 'password'
  tenant_id?: string
  domain?: string
  issuer?: string
  client_id: string
  enabled: boolean
  /** Google only: the Workspace admin that group sync acts as. */
  admin_email?: string
  /** leasegate reads its groups in the background (Entra ID, Google). */
  syncs: boolean
  /** The last sync that worked. */
  synced_at?: string
  sync_error?: string
}

export type AddIdPInput = Omit<
  IdP,
  'kind' | 'enabled' | 'syncs' | 'synced_at' | 'sync_error'
> & {
  kind: IdPKind
  client_secret: string
  /** Google only: the key file of a service account, for group sync. */
  service_account?: string
}

/** An empty secret or key keeps the stored one. */
export type UpdateIdPInput = Pick<
  AddIdPInput,
  'name' | 'client_id' | 'client_secret' | 'admin_email' | 'service_account'
>

export const idpKeys = {
  all: ['idps'] as const,
}

export function useIdPs() {
  return useQuery({
    queryKey: idpKeys.all,
    queryFn: () => api.get<IdP[]>('/api/idps'),
  })
}

/** Connects the first IdP, during setup. */
export function useSetupIdP() {
  return useChange((input: AddIdPInput) => api.put('/api/setup/idp', input))
}

export function useAddIdP() {
  return useChange((input: AddIdPInput) => api.post('/api/idps', input))
}

export function useUpdateIdP(id: string) {
  return useChange((input: UpdateIdPInput) => api.put(`/api/idps/${id}`, input))
}

export function useSyncIdP(id: string) {
  return useChange(() => api.post(`/api/idps/${id}/sync`))
}

export function useSetIdPEnabled(id: string) {
  return useChange((enabled: boolean) =>
    api.put(`/api/idps/${id}/enabled`, { enabled }),
  )
}
