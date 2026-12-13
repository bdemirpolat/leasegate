import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { http, HttpResponse } from 'msw'
import { expect, test } from 'vitest'
import { accessRequest } from '../../api/requests.mocks'
import { server } from '../../test/server'
import { renderWithQuery } from '../../test/render'
import { Queries } from './Queries'

test('an approver runs a waiting write with a code', async () => {
  const sent: unknown[] = []
  server.use(
    http.get('/api/requests/r1/queries', () =>
      HttpResponse.json([
        {
          id: 'q1',
          time: '2026-01-01T10:00:00Z',
          operation: 'deleteMany',
          database: 'shop',
          collection: 'orders',
          text: '{"filter":{}}',
          status: 'pending',
          matched: 12,
          documents: 0,
        },
      ]),
    ),
    http.post('/api/requests/r1/queries/q1/approve', async ({ request }) => {
      sent.push(await request.json())
      return new HttpResponse(null, { status: 204 })
    }),
  )
  const user = userEvent.setup()
  renderWithQuery(
    <Queries
      request={{ ...accessRequest, mode: 'query', can_decide_queries: true }}
    />,
  )
  expect(
    await screen.findByText(/Waits for approval, 12 documents matched/),
  ).toBeDefined()
  await user.click(screen.getByRole('button', { name: 'Approve and run' }))
  await user.type(screen.getByLabelText('6-digit code'), '123456')
  await user.click(screen.getByRole('button', { name: 'Run' }))
  expect(sent).toEqual([{ code: '123456' }])
})
