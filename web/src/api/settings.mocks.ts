import { http, HttpResponse } from 'msw'
import type {
  EmailSettings,
  MonitoringSettings,
  SaveEmailInput,
  SystemSettings,
} from './settings'

/** Fake mail settings API, off at the start. The bodies sent are recorded. */
export function emailHandlers() {
  const sent: SaveEmailInput[] = []
  const tested: unknown[] = []
  let settings: EmailSettings = {
    configured: false,
    host: '',
    port: 0,
    tls: '',
    username: '',
    from: '',
    has_password: false,
  }
  const handlers = [
    http.get('/api/settings/email', () => HttpResponse.json(settings)),
    http.put('/api/settings/email', async ({ request }) => {
      const body = (await request.json()) as SaveEmailInput
      sent.push(body)
      const { password, ...rest } = body
      settings = {
        ...rest,
        configured: true,
        has_password: password !== '' || settings.has_password,
      }
      return new HttpResponse(null, { status: 204 })
    }),
    http.post('/api/settings/email/test', async ({ request }) => {
      tested.push(await request.json())
      return HttpResponse.json(
        {
          code: 'email_failed',
          message: 'Could not send: 535 wrong password',
        },
        { status: 502 },
      )
    }),
  ]
  return { handlers, sent, tested }
}

/** Fake system settings API, debug mode off at the start. */
export function systemHandlers() {
  const sent: number[] = []
  let settings: SystemSettings = {
    version: 'v1.2.3',
    public_url: 'https://jit.example.com',
    listen: ':8080',
    debug_until: null,
    log_level_env: '',
  }
  const handlers = [
    http.get('/api/settings/system', () => HttpResponse.json(settings)),
    http.get('/api/settings/results', () => HttpResponse.json({ minutes: 30 })),
    http.get('/api/me', () =>
      HttpResponse.json({ is_owner: true, time_zone: 'UTC' }),
    ),
    http.get('/api/settings/history', () =>
      HttpResponse.json({ groups: [], users: [] }),
    ),
    http.get('/api/groups', () => HttpResponse.json([])),
    http.get('/api/group-labels', () => HttpResponse.json({})),
    http.get('/api/users', () => HttpResponse.json([])),
    http.put('/api/settings/debug', async ({ request }) => {
      const { hours } = (await request.json()) as { hours: number }
      sent.push(hours)
      settings = {
        ...settings,
        debug_until: hours ? '2030-01-01T00:00:00Z' : null,
      }
      return new HttpResponse(null, { status: 204 })
    }),
  ]
  return { handlers, sent }
}

/** Fake monitoring API, everything off at the start. */
export function monitoringHandlers() {
  const sent: unknown[] = []
  let settings: MonitoringSettings = {
    page_on: false,
    metrics_on: false,
    listen: '127.0.0.1:9464',
    has_password: false,
    otel: {
      on: false,
      endpoint: '',
      has_headers: false,
      metrics: true,
      traces: true,
      sample_percent: 10,
    },
  }
  const handlers = [
    http.get('/api/settings/monitoring', () => HttpResponse.json(settings)),
    http.put('/api/settings/monitoring', async ({ request }) => {
      const body = (await request.json()) as {
        page_on: boolean
        metrics_on: boolean
      }
      sent.push(body)
      const password = settings.has_password ? '' : 'MONITORPASSWORD'
      settings = { ...settings, ...body, has_password: true }
      return HttpResponse.json({ password })
    }),
  ]
  return { handlers, sent }
}
