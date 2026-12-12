import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, test } from 'vitest'
import { authHandlers } from './api/auth.mocks'
import { idpHandlers } from './api/idps.mocks'
import { requestHandlers } from './api/requests.mocks'
import { doneSetup, newSetup, setupHandlers } from './api/setup.mocks'
import { App } from './App'
import { server } from './test/server'
import { renderWithQuery } from './test/render'

const admin = {
  id: '1',
  email: 'ada@example.com',
  name: 'Ada',
  is_admin: true,
  idp_id: 'acme',
}

test('repair: change a client secret without a login', async () => {
  const user = userEvent.setup()
  const setup = setupHandlers(doneSetup)
  server.use(...setup.handlers, ...authHandlers(null))
  renderWithQuery(<App />, '/repair')

  await user.type(await screen.findByLabelText('Repair token'), ' token ')
  await user.selectOptions(
    screen.getByLabelText('Identity provider'),
    'Partner',
  )
  await user.type(screen.getByLabelText('New client secret'), 'new-secret')
  await user.click(screen.getByRole('button', { name: 'Save' }))

  await screen.findByRole('heading', { name: 'Saved' })
  expect(setup.repaired).toEqual([
    {
      token: 'token',
      idp_id: 'partner',
      client_id: '',
      client_secret: 'new-secret',
    },
  ])
})

test('setup: token, then IdP, then log in', async () => {
  const user = userEvent.setup()
  const setup = setupHandlers(newSetup)
  server.use(...setup.handlers, ...authHandlers(null))
  renderWithQuery(<App />)

  const token = await screen.findByLabelText('Setup token')
  await user.type(token, 'wrong')
  await user.click(screen.getByRole('button', { name: 'Continue' }))
  expect((await screen.findByRole('alert')).textContent).toBe(
    'The setup token is not valid.',
  )

  await user.clear(token)
  await user.type(token, 'good-token')
  await user.click(screen.getByRole('button', { name: 'Continue' }))

  await screen.findByRole('heading', { name: 'Connect your identity provider' })
  await user.type(screen.getByLabelText('Name'), 'Acme')
  await user.type(screen.getByLabelText('ID'), 'Acme')
  expect(screen.getByLabelText<HTMLInputElement>('Redirect URI').value).toBe(
    'http://localhost:8080/api/auth/callback/acme',
  )
  expect(screen.queryByLabelText('Issuer URL')).toBeNull()
  await user.type(
    screen.getByLabelText('Tenant ID'),
    ' 0b1a7e6f-7b0e-4a39-9d55-0d1c2b1e0001 ',
  )
  await user.type(screen.getByLabelText('Client ID'), 'app-id')
  await user.type(screen.getByLabelText('Client secret'), 's3cret')
  await user.click(screen.getByRole('button', { name: 'Save and continue' }))

  const login = await screen.findByRole('link', { name: 'Log in' })
  expect(login.getAttribute('href')).toBe('/api/auth/login/acme')
  expect(setup.saved).toEqual([
    {
      id: 'acme',
      name: 'Acme',
      kind: 'entra',
      tenant_id: '0b1a7e6f-7b0e-4a39-9d55-0d1c2b1e0001',
      client_id: 'app-id',
      client_secret: 's3cret',
    },
  ])
})

test('setup: the fields follow the IdP kind', async () => {
  const user = userEvent.setup()
  server.use(...setupHandlers(newSetup).handlers, ...authHandlers(null))
  renderWithQuery(<App />)
  await user.type(await screen.findByLabelText('Setup token'), 'good-token')
  await user.click(screen.getByRole('button', { name: 'Continue' }))

  const kind = await screen.findByLabelText('Identity provider')
  await user.selectOptions(kind, 'Google Workspace')
  expect(screen.getByLabelText('Workspace domain')).toBeDefined()
  expect(screen.queryByLabelText('Tenant ID')).toBeNull()
  await user.selectOptions(kind, 'Other OpenID Connect provider')
  expect(screen.getByLabelText('Issuer URL')).toBeDefined()
})

test('after setup, a visitor sees the login page with the login error', async () => {
  server.use(...setupHandlers(doneSetup).handlers, ...authHandlers(null))
  renderWithQuery(
    <App loginError="Your account is not allowed to log in here." />,
    '/requests/r1?x=1',
  )

  const login = await screen.findByRole('link', {
    name: 'Log in with Acme',
  })
  // After the login, the browser goes to the page that was asked for.
  expect(login.getAttribute('href')).toBe(
    '/api/auth/login/acme?next=%2Frequests%2Fr1%3Fx%3D1',
  )
  expect(
    screen
      .getByRole('link', { name: 'Log in with Partner' })
      .getAttribute('href'),
  ).toBe('/api/auth/login/partner?next=%2Frequests%2Fr1%3Fx%3D1')
  expect(screen.getByRole('alert').textContent).toBe(
    'Your account is not allowed to log in here.',
  )
})

test('a logged-in user sees who they are and can log out', async () => {
  const user = userEvent.setup()
  server.use(
    ...setupHandlers(doneSetup).handlers,
    ...authHandlers(admin),
    ...requestHandlers().handlers,
  )
  renderWithQuery(<App />)

  await screen.findByRole('heading', { name: 'Requests' })
  expect(screen.getByRole('link', { name: 'Ada' })).toBeDefined()

  await user.click(screen.getByRole('button', { name: 'Log out' }))
  await screen.findByRole('link', { name: 'Log in with Acme' })
})

test('an admin adds, changes and turns off identity providers', async () => {
  const user = userEvent.setup()
  const idps = idpHandlers([
    {
      id: 'acme',
      name: 'Acme',
      kind: 'oidc',
      issuer: 'https://login.acme.com',
      client_id: 'a',
      enabled: true,
      syncs: false,
    },
  ])
  server.use(
    ...setupHandlers(doneSetup).handlers,
    ...authHandlers(admin),
    ...idps.handlers,
    ...requestHandlers().handlers,
  )
  renderWithQuery(<App />)
  await user.click(
    await screen.findByRole('link', { name: 'Identity providers' }),
  )

  // The IdP you are logged in with cannot be turned off.
  await screen.findByText('You are logged in with this one.')
  expect(screen.queryByRole('button', { name: 'Turn off Acme' })).toBeNull()

  await user.click(
    screen.getByRole('button', { name: 'Add identity provider' }),
  )
  await user.type(screen.getByLabelText('Name'), 'Partner')
  await user.type(screen.getByLabelText('ID'), 'partner')
  await user.selectOptions(
    screen.getByLabelText('Identity provider'),
    'Google Workspace',
  )
  await user.type(screen.getByLabelText('Workspace domain'), 'partner.com')
  await user.type(screen.getByLabelText('Client ID'), 'p')
  await user.type(screen.getByLabelText('Client secret'), 's')
  await user.click(screen.getByRole('button', { name: 'Add' }))

  await user.click(await screen.findByRole('button', { name: 'Edit Partner' }))
  expect(screen.queryByLabelText('ID')).toBeNull()
  await user.type(screen.getByLabelText('Name'), ' Ltd')
  await user.click(screen.getByRole('button', { name: 'Save' }))

  await user.click(
    await screen.findByRole('button', { name: 'Turn off Partner Ltd' }),
  )
  await user.click(screen.getByRole('button', { name: 'Turn off' }))
  await screen.findByRole('button', { name: 'Turn on Partner Ltd' })

  expect(idps.sent).toEqual([
    {
      id: 'partner',
      name: 'Partner',
      kind: 'google',
      domain: 'partner.com',
      client_id: 'p',
      client_secret: 's',
    },
    { name: 'Partner Ltd', client_id: 'p', client_secret: '' },
    { enabled: false },
  ])
})
