import { screen } from '@testing-library/react'
import { http, HttpResponse } from 'msw'
import { expect, test } from 'vitest'
import { accessRequest } from '../../api/requests.mocks'
import { server } from '../../test/server'
import { renderWithQuery } from '../../test/render'
import { Queries } from './Queries'
import { Result } from './Result'

const expires_at = '2030-01-01T00:00:00Z'

function open(body: object, access: 'read' | 'write' = 'read') {
  server.use(
    http.get('/api/requests/r1/result', () =>
      HttpResponse.json({ ...body, expires_at }),
    ),
  )
  renderWithQuery(
    <Result request={{ ...accessRequest, access, result_until: expires_at }} />,
  )
}

test('shows the documents of a read', async () => {
  open({ result: { count: 1, documents: [{ total: 5 }] } })
  expect(await screen.findByText(/"total": 5/)).toBeDefined()
  expect(screen.getByRole('button', { name: 'Download JSON' })).toBeDefined()
})

test('counts one changed document in the singular', async () => {
  open({ result: { count: 1 } }, 'write')
  const count = await screen.findByText('1 document')
  expect(count.parentElement?.textContent).toBe('1 document changed.')
})

test('shows why MongoDB refused the query', async () => {
  open({ error: 'BadValue: unknown operator: $nope' })
  expect(
    await screen.findByText('BadValue: unknown operator: $nope'),
  ).toBeDefined()
})

test('says that the result was deleted', () => {
  renderWithQuery(
    <Result request={{ ...accessRequest, result_deleted: true }} />,
  )
  expect(screen.getByText(/The result was deleted/)).toBeDefined()
})

test('a failed query without a reason in the log does not say undefined', async () => {
  server.use(
    http.get('/api/requests/r1/queries', () =>
      HttpResponse.json([
        {
          id: 'q1',
          operation: 'find',
          database: 'shop',
          collection: 'orders',
          text: '{}',
          status: 'failed',
          time: '2026-01-01T00:00:00Z',
        },
      ]),
    ),
  )
  renderWithQuery(<Queries request={accessRequest} />)
  expect(await screen.findByText(/^Failed/)).toBeDefined()
  expect(screen.queryByText(/undefined/)).toBeNull()
})
