import { http, HttpResponse } from 'msw'
import type { Me } from './auth'

/** Fake auth API. `me` null means nobody is logged in. */
export function authHandlers(initial: Me | null) {
  let me = initial
  return [
    http.get('/api/me', () =>
      me === null
        ? HttpResponse.json(
            { code: 'not_authenticated', message: 'Please log in.' },
            { status: 401 },
          )
        : HttpResponse.json(me),
    ),
    http.post('/api/auth/logout', () => {
      me = null
      return new HttpResponse(null, { status: 204 })
    }),
  ]
}
