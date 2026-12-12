import { http, HttpResponse } from 'msw'
import type { SaveClusterInput } from './clusters'

/**
 * Fake API behind the database form, with one IdP and no groups. Its server
 * is not encrypted. The bodies sent are recorded in `sent`.
 */
export function clusterHandlers() {
  const sent: SaveClusterInput[] = []
  const handlers = [
    http.get('/api/idps', () =>
      HttpResponse.json([
        {
          id: 'acme',
          name: 'Acme',
          kind: 'oidc',
          client_id: 'x',
          enabled: true,
        },
      ]),
    ),
    http.get('/api/groups', () => HttpResponse.json([])),
    http.post('/api/clusters', async ({ request }) => {
      const body = (await request.json()) as SaveClusterInput
      sent.push(body)
      if (!body.allow_no_tls) {
        return HttpResponse.json(
          { code: 'tls_required', message: 'The connection is not encrypted.' },
          { status: 400 },
        )
      }
      return HttpResponse.json({ saved: true, steps: [] })
    }),
  ]
  return { handlers, sent }
}
