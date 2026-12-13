import { useQuery } from '@tanstack/react-query'
import { useChange } from './change'
import { api } from './client'

export type Agent = {
  id: string
  name: string
  created_at: string
  expires_at: string
  /** May approve where its owner may and the policy step allows agents. */
  approves: boolean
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
  return useChange((input: { name: string; approves: boolean }) =>
    api.post<NewAgent>('/api/me/agents', input),
  )
}

export function useDeleteAgent() {
  return useChange((id: string) => api.delete(`/api/me/agents/${id}`))
}
