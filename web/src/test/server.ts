import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'

/** The fake API for tests. Each test adds the handlers it needs with server.use(). */
export const server = setupServer(
  // Many pages ask for this; no test group needs another name.
  http.get('/api/group-labels', () => HttpResponse.json({})),
)
