import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { http, HttpResponse } from 'msw'
import { expect, test } from 'vitest'
import { server } from '../../test/server'
import { renderWithQuery } from '../../test/render'
import { AgentKeys } from './AgentKeys'

test('shows a new agent key once, with how to connect', async () => {
  const sent: unknown[] = []
  server.use(
    http.get('/api/me/agents', () => HttpResponse.json([])),
    http.post('/api/me/agents', async ({ request }) => {
      sent.push(await request.json())
      return HttpResponse.json({
        id: 'a1',
        name: 'helper',
        token: 'lg_agent_X',
        expires_at: '2030-01-01T00:00:00Z',
      })
    }),
  )
  const user = userEvent.setup()
  renderWithQuery(<AgentKeys />)
  expect(await screen.findByText('You have no agent keys.')).toBeDefined()
  await user.type(screen.getByLabelText('New agent name'), ' helper ')
  await user.click(screen.getByRole('button', { name: 'Make key' }))
  expect((await screen.findByLabelText<HTMLTextAreaElement>('Key')).value).toBe(
    'lg_agent_X',
  )
  expect(screen.getByLabelText<HTMLTextAreaElement>('Header').value).toBe(
    'Authorization: Bearer lg_agent_X',
  )
  expect(sent).toEqual([{ name: 'helper', approves: false }])
})
