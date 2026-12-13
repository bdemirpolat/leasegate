import { useQuery } from '@tanstack/react-query'
import { useChange } from './change'
import { api } from './client'

export type Agent = {
  id: string
  name: string
  created_at: string
  expires_at: string
}

/** A new key. The server sends the token once. */
export type NewAgent = Agent & { token: string }

export const agentKeys = { all: ['agents'] as const }

export function useAgents() {
  return useQuery({
    queryKey: agentKeys.all,
    queryFn: () => api.get<Agent[]>('/api/me/agents'),
  })
}

export function useCreateAgent() {
  return useChange((name: string) =>
    api.post<NewAgent>('/api/me/agents', { name }),
  )
}

export function useDeleteAgent() {
  return useChange((id: string) => api.delete(`/api/me/agents/${id}`))
}
