import { http, HttpResponse } from 'msw'
import type { Cluster } from './clusters'
import type { Notification } from './me'
import type { Policy } from './policies'
import type { AccessRequest } from './requests'

type Data = {
  clusters?: Cluster[]
  access?: Policy[]
  requests?: AccessRequest[]
  notifications?: Notification[]
}

/**
 * Fake API behind the request pages. Every list is empty unless given. The
 * bodies sent are recorded in `sent`.
 */
export function requestHandlers(data: Data = {}) {
  let requests = data.requests ?? []
  const sent: unknown[] = []
  const idempotencyKeys: (string | null)[] = []
  const change = (id: unknown, fields: Partial<AccessRequest>) => {
    requests = requests.map((r) => (r.id === id ? { ...r, ...fields } : r))
    return new HttpResponse(null, { status: 204 })
  }
  const handlers = [
    http.get('/api/clusters', () => HttpResponse.json(data.clusters ?? [])),
    http.get('/api/notifications', () =>
      HttpResponse.json(data.notifications ?? []),
    ),
    http.get('/api/access', () => HttpResponse.json(data.access ?? [])),
    http.get('/api/requests', ({ request }) => {
      const view = new URL(request.url).searchParams.get('view')
      return HttpResponse.json(
        view === 'approve' ? requests.filter((r) => r.can_approve) : requests,
      )
    }),
    http.get('/api/requests/:id', ({ params }) =>
      HttpResponse.json(requests.find((r) => r.id === params.id)),
    ),
    http.post('/api/requests', async ({ request }) => {
      idempotencyKeys.push(request.headers.get('Idempotency-Key'))
      sent.push(await request.json())
      requests = [accessRequest]
      return HttpResponse.json(accessRequest)
    }),
    http.post('/api/requests/:id/approve', async ({ request, params }) => {
      const body = (await request.json()) as { code: string }
      sent.push(body)
      if (body.code !== '123456') {
        return HttpResponse.json(
          { code: 'code_wrong', message: 'The code is wrong.' },
          { status: 403 },
        )
      }
      return change(params.id, { status: 'approved', can_approve: false })
    }),
    http.post('/api/requests/:id/take', ({ params }) => {
      const expires_at = new Date(Date.now() + 30 * 60_000).toISOString()
      change(params.id, {
        status: 'active',
        can_take: false,
        can_new_password: true,
        expires_at,
      })
      return HttpResponse.json({
        username: 'jit_1',
        password: 'pw',
        uri: 'mongodb://jit_1:pw@db/',
        expires_at,
      })
    }),
    http.post('/api/requests/:id/password', ({ params }) => {
      const req = requests.find((r) => r.id === params.id)
      const expires_at =
        req?.expires_at ?? new Date(Date.now() + 30 * 60_000).toISOString()
      return HttpResponse.json({
        username: 'jit_2',
        password: 'pw2',
        uri: 'mongodb://jit_2:pw2@db/',
        expires_at,
      })
    }),
  ]
  return { handlers, sent, idempotencyKeys }
}

export const accessRequest: AccessRequest = {
  id: 'r1',
  requester: { id: '2', idp_id: 'acme', email: 'dev@example.com', name: 'Dev' },
  cluster_name: 'Shop',
  policy_name: 'Read orders',
  resources: ['shop.orders'],
  access: 'read',
  minutes: 30,
  reason: 'ticket 1',
  status: 'pending',
  steps: [
    { approvers: ['acme/team-leads'], require_code: true, allow_agents: false },
  ],
  approvals: [],
  created_at: '2026-01-01T10:00:00Z',
  can_approve: false,
  can_cancel: false,
  can_take: false,
  can_new_password: false,
  can_revoke: false,
  can_run: false,
}
