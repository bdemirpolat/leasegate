import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { http, HttpResponse } from 'msw'
import { expect, test } from 'vitest'
import { server } from '../../test/server'
import { renderWithQuery } from '../../test/render'
import { LoginPage } from './LoginPage'

test('the first admin goes from login to setting up the account', async () => {
  const sent: unknown[] = []
  server.use(
    http.post('/api/auth/password', async ({ request }) => {
      sent.push(await request.json())
      return HttpResponse.json({ enroll: 'TOKEN' })
    }),
  )
  const user = userEvent.setup()
  renderWithQuery(<LoginPage idps={[]} passwordLogin />)
  await user.type(screen.getByLabelText('Email'), 'admin@example.com')
  await user.type(screen.getByLabelText('Password'), 'first-password-1')
  await user.click(screen.getByRole('button', { name: 'Log in' }))
  expect(
    await screen.findByRole('heading', { name: 'Set up your account' }),
  ).toBeDefined()
  expect(sent).toEqual([
    { email: 'admin@example.com', password: 'first-password-1', code: '' },
  ])
})
