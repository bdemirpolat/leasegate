import { http, HttpResponse } from 'msw'
import type { AddIdPInput } from './idps'
import type { SetupStatus } from './setup'

export const newSetup: SetupStatus = {
  completed: false,
  idps: [],
  password_login: false,
  redirect_base: 'http://localhost:8080/api/auth/callback/',
}

export const doneSetup: SetupStatus = {
  ...newSetup,
  completed: true,
  password_login: false,
  idps: [
    { id: 'acme', name: 'Acme' },
    { id: 'partner', name: 'Partner' },
  ],
}

/** Fake setup API. The token "good-token" is accepted; saved IdPs are recorded in `saved`. */
export function setupHandlers(initial: SetupStatus) {
  let status = initial
  const saved: AddIdPInput[] = []
  const repaired: unknown[] = []
  const handlers = [
    http.get('/api/setup', () => HttpResponse.json(status)),
    http.post('/api/setup/verify', async ({ request }) => {
      const body = (await request.json()) as { token: string }
      if (body.token !== 'good-token') {
        return HttpResponse.json(
          {
            code: 'invalid_setup_token',
            message: 'The setup token is not valid.',
          },
          { status: 403 },
        )
      }
      return new HttpResponse(null, { status: 204 })
    }),
    http.put('/api/setup/idp', async ({ request }) => {
      const body = (await request.json()) as AddIdPInput
      saved.push(body)
      status = { ...status, idps: [{ id: body.id, name: body.name }] }
      return new HttpResponse(null, { status: 204 })
    }),
    http.post('/api/repair', async ({ request }) => {
      repaired.push(await request.json())
      return new HttpResponse(null, { status: 204 })
    }),
  ]
  return { handlers, saved, repaired }
}
