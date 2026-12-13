import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { http, HttpResponse } from 'msw'
import { expect, test } from 'vitest'
import { renderWithQuery } from '../../test/render'
import { server } from '../../test/server'
import { HistoryPage } from './HistoryPage'

const person = (email: string) => ({
  id: email,
  idp_id: 'acme',
  email,
  name: '',
})

test('the history shows who asked, who approved and what ran', async () => {
  const user = userEvent.setup()
  server.use(
    http.get('/api/history/queries', () =>
      HttpResponse.json([
        {
          id: 'q1',
          request_id: 'r1',
          time: '2030-01-01T00:00:00Z',
          operation: 'find',
          database: 'shop',
          collection: 'coupons',
          text: '{"filter":{"code":"WELCOME"}}',
          status: 'done',
          matched: 0,
          documents: 3,
          requester: person('dev@x.com'),
          approvals: [{ by: person('lead@x.com') }],
          cluster_name: 'Prod',
          reason: 'ticket 7',
        },
      ]),
    ),
    http.get('/api/history/requests', () => HttpResponse.json([])),
  )
  renderWithQuery(<HistoryPage owner={false} />, '/history')

  await screen.findByText('find on shop.coupons')
  screen.getByText('dev@x.com')
  screen.getByText('lead@x.com')
  screen.getByText('Done: 3 documents')
  screen.getByText(/WELCOME/)
  expect(screen.getByRole('link', { name: /Open request/ })).toHaveProperty(
    'pathname',
    '/requests/r1',
  )
  expect(screen.queryByRole('link', { name: /Choose who else/ })).toBeNull()

  await user.click(screen.getByRole('link', { name: 'Access requests' }))
  await screen.findByText('Nobody has asked for access yet.')
})
