import { http, HttpResponse } from 'msw'
import type { AddIdPInput, IdP, UpdateIdPInput } from './idps'

/** Fake IdP admin API. Changes are kept, and the bodies sent are recorded in `sent`. */
export function idpHandlers(initial: IdP[]) {
  let idps = initial
  const sent: unknown[] = []
  const change = (id: unknown, fields: Partial<IdP>) => {
    idps = idps.map((p) => (p.id === id ? { ...p, ...fields } : p))
    return new HttpResponse(null, { status: 204 })
  }
  const handlers = [
    http.get('/api/idps', () => HttpResponse.json(idps)),
    http.post('/api/idps', async ({ request }) => {
      const body = (await request.json()) as AddIdPInput
      sent.push(body)
      if (idps.some((p) => p.id === body.id)) {
        return HttpResponse.json(
          { code: 'idp_exists', message: 'This ID already exists.' },
          { status: 409 },
        )
      }
      const { client_secret: _, ...idp } = body
      idps = [...idps, { ...idp, enabled: true, syncs: false }]
      return new HttpResponse(null, { status: 204 })
    }),
    http.put('/api/idps/:id', async ({ request, params }) => {
      const body = (await request.json()) as UpdateIdPInput
      sent.push(body)
      return change(params.id, { name: body.name, client_id: body.client_id })
    }),
    http.put('/api/idps/:id/enabled', async ({ request, params }) => {
      const body = (await request.json()) as { enabled: boolean }
      sent.push(body)
      return change(params.id, body)
    }),
  ]
  return { handlers, sent }
}
