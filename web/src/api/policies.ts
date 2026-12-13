import { useQuery } from '@tanstack/react-query'
import { useChange } from './change'
import { api } from './client'

export type Access = 'read' | 'write'

export const accessLabels: Record<Access, string> = {
  read: 'Read',
  write: 'Read and write',
}

/** A step asks for a code or lets agents approve, never both. */
export type PolicyStep = {
  approvers: string[]
  require_code: boolean
  allow_agents: boolean
}

/** Who uses a policy: '' is people, the others are agents. */
export type AgentMode = '' | 'credential' | 'query'

export type SavePolicyInput = {
  cluster_id: string
  name: string
  requesters: string[]
  resources: string[]
  access: Access
  max_minutes: number
  steps: PolicyStep[]
  agents?: AgentMode
  /** People only: one approved query at a time, and no temporary user. */
  queries?: boolean
  /** Agents that write through leasegate: documents per write. */
  max_write_documents?: number
  /** Agents in query mode: what one request may read. */
  max_read_documents?: number
  max_read_mb?: number
}

/** What the "Used by" list of a policy holds. */
export type PolicyUse = AgentMode | 'queries'

export const policyUseLabels: Record<PolicyUse, string> = {
  '': 'People, with a temporary user',
  queries: 'People, one approved query at a time',
  credential: 'Agents, with a temporary user',
  query: 'Agents, queries through leasegate',
}

export function policyUse(p: SavePolicyInput): PolicyUse {
  return p.queries ? 'queries' : (p.agents ?? '')
}

export type Policy = SavePolicyInput & {
  id: string
  cluster_name: string
  /** Approvers of a code step with no authenticator app yet. */
  without_app?: string[]
}

export const policyKeys = {
  all: ['policies'] as const,
  access: ['access'] as const,
}

/** The policies the user manages. */
export function usePolicies() {
  return useQuery({
    queryKey: policyKeys.all,
    queryFn: () => api.get<Policy[]>('/api/policies'),
  })
}

/** The policies the user can ask for access with. */
export function useAccess() {
  return useQuery({
    queryKey: policyKeys.access,
    queryFn: () => api.get<Policy[]>('/api/access'),
  })
}

export function useSavePolicy(id?: string) {
  return useChange((input: SavePolicyInput) =>
    id === undefined
      ? api.post('/api/policies', input)
      : api.put(`/api/policies/${id}`, input),
  )
}

export function useDeletePolicy() {
  return useChange((id: string) => api.delete(`/api/policies/${id}`))
}
