import { screen } from '@testing-library/react'
import { http, HttpResponse } from 'msw'
import { expect, test } from 'vitest'
import type { ActivityAccess } from '../../api/history'
import { server } from '../../test/server'
import { renderWithQuery } from '../../test/render'
import { ActivityPage } from './ActivityPage'
import { graph } from './graph'

const access = (email: string, resource: string, write = false) => ({
  who: { id: email, idp_id: 'acme', email, name: '' },
  cluster_name: 'Shop',
  resource,
  write,
  requests: 1,
  queries: 0,
})

test('shows who reached what and who approved', async () => {
  server.use(
    http.get('/api/history/activity', () =>
      HttpResponse.json({
        access: [access('dev@x.com', 'shop.orders', true)],
        truncated: false,
        hours: [],
        approved: 1,
        rejected: 0,
        decisions: [
          {
            id: 'e1',
            time: '2026-12-13T10:00:00Z',
            by: 'lead@x.com (acme), agent bot',
            rejected: false,
            request_id: 'r1',
            requester: access('dev@x.com', '').who,
            cluster_name: 'Shop',
            resources: ['shop.orders'],
            access: 'read',
          },
        ],
      }),
    ),
  )
  renderWithQuery(<ActivityPage />)
  expect(await screen.findByText('lead@x.com (acme), agent bot')).toBeTruthy()
  expect(screen.getAllByText('shop.orders').length).toBeGreaterThan(0)
  expect(screen.getByText('orders')).toBeTruthy()
})

test('puts what does not fit into one box', () => {
  const many: ActivityAccess[] = Array.from({ length: 14 }, (_, i) =>
    access(`u${i}@x.com`, 'shop.orders'),
  )
  const { columns, links } = graph(many)
  expect(columns[0]).toHaveLength(10)
  expect(columns[0].at(-1)?.label).toBe('5 more')
  expect(links.find((l) => l.from === 'more0')?.weight).toBe(5)
})
