import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { http, HttpResponse } from 'msw'
import { expect, test } from 'vitest'
import { authHandlers } from '../../api/auth.mocks'
import type { Policy } from '../../api/policies'
import { accessRequest, requestHandlers } from '../../api/requests.mocks'
import { doneSetup, setupHandlers } from '../../api/setup.mocks'
import { App } from '../../App'
import { renderWithQuery } from '../../test/render'
import { server } from '../../test/server'

const me = {
  id: '2',
  email: 'dev@example.com',
  name: 'Dev',
  is_admin: false,
  idp_id: 'acme',
}

const policy: Policy = {
  id: 'p1',
  cluster_id: 'shop',
  cluster_name: 'Shop',
  name: 'Read orders',
  requesters: ['acme/developers'],
  resources: ['shop.orders', 'shop.coupons'],
  access: 'read',
  max_minutes: 30,
  steps: [
    { approvers: ['acme/team-leads'], require_code: true, allow_agents: false },
  ],
}

function open(path: string, data: Parameters<typeof requestHandlers>[0]) {
  const requests = requestHandlers(data)
  server.use(
    ...setupHandlers(doneSetup).handlers,
    ...authHandlers(me),
    ...requests.handlers,
  )
  renderWithQuery(<App />, path)
  return requests
}

test('a developer asks for access', async () => {
  const user = userEvent.setup()
  const { sent, idempotencyKeys } = open('/', { access: [policy] })
  await user.click(await screen.findByRole('link', { name: 'Ask for access' }))

  const send = await screen.findByRole('button', { name: 'Send request' })
  expect(send).toHaveProperty('disabled', true) // no collection chosen yet
  await user.click(screen.getByLabelText('shop.orders'))
  expect(screen.queryByLabelText('Access')).toBeNull() // a read policy
  await user.type(screen.getByLabelText('Reason'), 'ticket 1')
  await user.click(send)

  await screen.findByRole('heading', { name: 'Access to Shop' })
  expect(idempotencyKeys).toHaveLength(1)
  expect(idempotencyKeys[0]).toMatch(/^[0-9a-f-]{36}$/)
  expect(sent).toEqual([
    {
      policy_id: 'p1',
      resources: ['shop.orders'],
      access: 'read',
      minutes: 30,
      reason: 'ticket 1',
    },
  ])
})

test('a request sent again keeps its key until it changes', async () => {
  const user = userEvent.setup()
  open('/requests/new', { access: [policy] })
  const keys: (string | null)[] = []
  server.use(
    // The answer is lost every time, so the user sends again.
    http.post('/api/requests', ({ request }) => {
      keys.push(request.headers.get('Idempotency-Key'))
      return HttpResponse.error()
    }),
  )
  await user.click(await screen.findByLabelText('shop.orders'))
  await user.type(screen.getByLabelText('Reason'), 'ticket 1')
  const send = screen.getByRole('button', { name: 'Send request' })
  await user.click(send)
  await screen.findByRole('alert')
  await user.click(send)
  await waitFor(() => expect(keys).toHaveLength(2))
  await user.type(screen.getByLabelText('Reason'), ' again')
  await user.click(send)
  await waitFor(() => expect(keys).toHaveLength(3))
  expect(keys[1]).toBe(keys[0])
  expect(keys[2]).not.toBe(keys[0])
})

test('an approver needs the right code', async () => {
  const user = userEvent.setup()
  const { sent } = open('/requests/r1', {
    requests: [{ ...accessRequest, can_approve: true }],
  })
  await user.click(await screen.findByRole('button', { name: 'Approve' }))
  const code = await screen.findByLabelText('6-digit code')
  await user.type(code, '000000')
  await user.click(screen.getByRole('button', { name: 'Approve' }))
  expect((await screen.findByRole('alert')).textContent).toBe(
    'The code is wrong.',
  )
  await user.clear(code)
  await user.type(code, '123456')
  await user.click(screen.getByRole('button', { name: 'Approve' }))
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  expect(screen.getByText('Approved')).toBeDefined()
  expect(sent).toEqual([{ code: '000000' }, { code: '123456' }])
})

test('the password is shown once', async () => {
  const user = userEvent.setup()
  open('/requests/r1', {
    requests: [{ ...accessRequest, status: 'approved', can_take: true }],
  })
  await user.click(await screen.findByRole('button', { name: 'Take access' }))
  const password = await screen.findByLabelText<HTMLTextAreaElement>('Password')
  expect(password.value).toBe('pw')
  await user.keyboard('{Escape}') // must not close it by accident
  expect(screen.getByLabelText('Password')).toBeDefined()
  await user.click(screen.getByRole('button', { name: 'I copied it' }))
  expect(screen.queryByLabelText('Password')).toBeNull()
  expect(screen.getByText('Active')).toBeDefined()
})

test('a requester can replace the password of active access', async () => {
  const user = userEvent.setup()
  open('/requests/r1', {
    requests: [
      {
        ...accessRequest,
        status: 'active',
        can_new_password: true,
        expires_at: new Date(Date.now() + 20 * 60_000).toISOString(),
      },
    ],
  })
  await user.click(await screen.findByRole('button', { name: 'New password' }))
  await screen.findByRole('heading', { name: 'Make a new password?' })
  await user.click(screen.getByRole('button', { name: 'New password' }))
  const password = await screen.findByLabelText<HTMLTextAreaElement>('Password')
  expect(password.value).toBe('pw2')
  await user.click(screen.getByRole('button', { name: 'I copied it' }))
  expect(screen.queryByLabelText('Password')).toBeNull()
})

test('a normal user cannot open the admin pages', async () => {
  open('/databases', {})
  await screen.findByRole('heading', { name: 'Page not found' })
  expect(screen.queryByRole('link', { name: 'Databases' })).toBeNull()
})

test('an example fills the query and its operation', async () => {
  const user = userEvent.setup()
  open('/requests/new', { access: [{ ...policy, queries: true }] })
  await user.click(await screen.findByText(/^Examples:/))
  await user.click(
    screen.getByRole('button', {
      name: 'Use the example: Distinct values of a field',
    }),
  )
  expect(screen.getByLabelText('Operation')).toHaveProperty(
    'value',
    'aggregate',
  )
  expect(screen.getByLabelText('Query (JSON)')).toHaveProperty(
    'value',
    expect.stringContaining('"$group"'),
  )
})

test('an approver sees what an agent has read', async () => {
  open('/requests/r1', {
    requests: [
      {
        ...accessRequest,
        mode: 'query',
        reading: {
          documents: 120,
          max_documents: 1000,
          bytes: 1_572_864,
          max_bytes: 5_242_880,
          agent_documents_24h: 340,
        },
      },
    ],
  })
  server.use(http.get('/api/requests/r1/queries', () => HttpResponse.json([])))
  expect(
    await screen.findByText('120 of 1000 documents, 1.5 MB of 5 MB'),
  ).toBeDefined()
  expect(screen.getByText('340 documents read, all requests')).toBeDefined()
})
