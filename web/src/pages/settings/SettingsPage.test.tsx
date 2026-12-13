import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { http, HttpResponse } from 'msw'
import { expect, test } from 'vitest'
import {
  emailHandlers,
  monitoringHandlers,
  systemHandlers,
} from '../../api/settings.mocks'
import { renderWithQuery } from '../../test/render'
import { server } from '../../test/server'
import { SettingsPage } from './SettingsPage'

test('an admin turns email on and sees why a test failed', async () => {
  const user = userEvent.setup()
  const { handlers, sent, tested } = emailHandlers()
  server.use(
    ...handlers,
    ...systemHandlers().handlers,
    ...monitoringHandlers().handlers,
  )
  renderWithQuery(<SettingsPage address="admin@example.com" />)

  await screen.findByText('Email is off.')
  expect(screen.queryByRole('button', { name: 'Send test email' })).toBeNull()
  await user.type(screen.getByLabelText('Mail server'), 'smtp.example.com')
  await user.type(screen.getByLabelText('User name'), 'jit')
  await user.type(screen.getByLabelText('Password'), 'mail-password')
  await user.type(screen.getByLabelText('Sender'), 'jit@example.com')
  await user.click(screen.getByRole('button', { name: 'Save email' }))

  await screen.findByText('Email is on.')
  expect(sent[0]).toMatchObject({ port: 587, tls: 'starttls' })
  expect(screen.getByLabelText('Password')).toHaveProperty('value', '')

  await user.click(screen.getByRole('button', { name: 'Send test email' }))
  const to = screen.getByLabelText('Send to')
  expect(to).toHaveProperty('value', 'admin@example.com')
  expect(to).toHaveProperty('placeholder', 'admin@example.com')
  await user.clear(to)
  await user.type(to, 'ops@example.com')
  await user.click(screen.getByRole('button', { name: 'Send' }))
  const alert = await screen.findByRole('alert')
  expect(alert.textContent).toContain('535 wrong password')
  expect(tested).toEqual([{ to: 'ops@example.com' }])
})

test('an admin turns debug mode on and off', async () => {
  const user = userEvent.setup()
  const { handlers, sent } = systemHandlers()
  server.use(
    ...handlers,
    ...emailHandlers().handlers,
    ...monitoringHandlers().handlers,
  )
  renderWithQuery(<SettingsPage address="admin@example.com" />)

  await screen.findByText('Debug mode is off.')
  await screen.findByText('Version: v1.2.3')
  await user.selectOptions(screen.getByLabelText('Debug mode for'), '8 hours')
  await user.click(screen.getByRole('button', { name: 'Turn on' }))
  await screen.findByText(/Debug mode is on until/)
  // Email is off, so the only "Turn off" is the one of debug mode.
  await user.click(screen.getByRole('button', { name: 'Turn off' }))
  await screen.findByText('Debug mode is off.')
  expect(sent).toEqual([8, 0])
})

test('an admin turns the monitoring page on and gets the password once', async () => {
  const user = userEvent.setup()
  const { handlers, sent } = monitoringHandlers()
  server.use(
    ...handlers,
    ...emailHandlers().handlers,
    ...systemHandlers().handlers,
  )
  renderWithQuery(<SettingsPage address="admin@example.com" />)

  await user.click(await screen.findByLabelText('Monitoring page'))
  await user.click(screen.getByRole('button', { name: 'Save monitoring' }))

  const password = await screen.findByLabelText(
    'Password of the monitoring port',
  )
  expect(password).toHaveProperty('value', 'MONITORPASSWORD')
  screen.getByText(/User name: admin/)
  expect(sent).toEqual([{ page_on: true, metrics_on: false }])
})

test('the owner lets a group and a person see the history', async () => {
  const user = userEvent.setup()
  const sent: unknown[] = []
  server.use(
    http.put('/api/settings/history', async ({ request }) => {
      sent.push(await request.json())
      return new HttpResponse(null, { status: 204 })
    }),
    // A saved group that no longer exists is not sent again.
    http.get('/api/settings/history', () =>
      HttpResponse.json({ groups: ['acme/gone'], users: [] }),
    ),
    http.get('/api/groups', () =>
      HttpResponse.json([
        { id: 'acme/dba', name: 'dba', idp_id: 'acme', members: [] },
      ]),
    ),
    http.get('/api/users', () =>
      HttpResponse.json([
        { id: 'u1', email: 'ada@x.com', idp_id: 'acme', is_admin: false },
      ]),
    ),
    ...systemHandlers().handlers,
    ...emailHandlers().handlers,
    ...monitoringHandlers().handlers,
  )
  renderWithQuery(<SettingsPage address="admin@example.com" />)

  await user.click(await screen.findByLabelText('acme/dba'))
  await user.click(screen.getByLabelText('ada@x.com (acme)'))
  await user.click(screen.getByRole('button', { name: 'Save history access' }))
  await screen.findByText('Saved.')
  expect(sent).toEqual([{ groups: ['acme/dba'], users: ['u1'] }])
})
