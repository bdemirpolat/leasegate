import { useQuery } from '@tanstack/react-query'
import { useChange } from './change'
import { api } from './client'

export type EmailTLS = 'starttls' | 'tls' | 'none'

/** The mail server. The password is never sent to the browser. */
export type EmailSettings = {
  configured: boolean
  host: string
  port: number
  tls: EmailTLS | ''
  username: string
  from: string
  has_password: boolean
}

/** An empty password keeps the stored one. */
export type SaveEmailInput = {
  host: string
  port: number
  tls: EmailTLS
  username: string
  password: string
  from: string
}

/** Read-only values of the server, and debug mode. */
export type SystemSettings = {
  version: string
  public_url: string
  listen: string
  debug_until: string | null
  /** LEASEGATE_LOG_LEVEL, or ''. When set it wins over debug mode. */
  log_level_env: 'info' | 'debug' | ''
  /** The zone the server writes dates in. */
  time_zone: string
}

export const settingsKeys = {
  email: ['settings', 'email'] as const,
  system: ['settings', 'system'] as const,
  monitoring: ['settings', 'monitoring'] as const,
  results: ['settings', 'results'] as const,
}

/** How long the result of a query is kept. */
export type ResultSettings = { minutes: number }

export function useResultSettings() {
  return useQuery({
    queryKey: settingsKeys.results,
    queryFn: () => api.get<ResultSettings>('/api/settings/results'),
  })
}

export function useSaveResultSettings() {
  return useChange((input: ResultSettings) =>
    api.put('/api/settings/results', input),
  )
}

export function useSystemSettings() {
  return useQuery({
    queryKey: settingsKeys.system,
    queryFn: () => api.get<SystemSettings>('/api/settings/system'),
  })
}

/** 0 hours turns debug mode off. */
export function useSetDebug() {
  return useChange((hours: number) => api.put('/api/settings/debug', { hours }))
}

export function useEmailSettings() {
  return useQuery({
    queryKey: settingsKeys.email,
    queryFn: () => api.get<EmailSettings>('/api/settings/email'),
  })
}

export function useSaveEmail() {
  return useChange((input: SaveEmailInput) =>
    api.put('/api/settings/email', input),
  )
}

export function useDeleteEmail() {
  return useChange(() => api.delete('/api/settings/email'))
}

export function useTestEmail() {
  return useChange((to: string) => api.post('/api/settings/email/test', { to }))
}

/** The monitoring port and OpenTelemetry. Secrets are never sent back. */
export type MonitoringSettings = {
  page_on: boolean
  metrics_on: boolean
  listen: string
  has_password: boolean
  otel: {
    on: boolean
    endpoint: string
    has_headers: boolean
    metrics: boolean
    traces: boolean
    sample_percent: number
  }
}

/** Empty headers keep the stored ones. */
export type SaveOTelInput = {
  on: boolean
  endpoint: string
  headers: string
  remove_headers: boolean
  metrics: boolean
  traces: boolean
  sample_percent: number
}

/** Shown once. Empty: the old password still works. */
export type MonitorPassword = { password: string }

export function useMonitoringSettings() {
  return useQuery({
    queryKey: settingsKeys.monitoring,
    queryFn: () => api.get<MonitoringSettings>('/api/settings/monitoring'),
  })
}

export function useSaveMonitoring() {
  return useChange((input: { page_on: boolean; metrics_on: boolean }) =>
    api.put<MonitorPassword>('/api/settings/monitoring', input),
  )
}

export function useNewMonitorPassword() {
  return useChange(() =>
    api.post<MonitorPassword>('/api/settings/monitoring/password'),
  )
}

export function useSaveOTel() {
  return useChange((input: SaveOTelInput) =>
    api.put('/api/settings/otel', input),
  )
}

export function useTestOTel() {
  return useChange((input: SaveOTelInput) =>
    api.post('/api/settings/otel/test', input),
  )
}

export function useSaveTimeZone() {
  return useChange((time_zone: string) =>
    api.put('/api/settings/time-zone', { time_zone }),
  )
}
