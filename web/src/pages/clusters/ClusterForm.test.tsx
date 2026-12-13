import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, test, vi } from 'vitest'
import { clusterHandlers } from '../../api/clusters.mocks'
import { renderWithQuery } from '../../test/render'
import { server } from '../../test/server'
import { ClusterForm } from './ClusterForm'

test('an unencrypted connection is saved only after the warning', async () => {
  const user = userEvent.setup()
  const { handlers, sent } = clusterHandlers()
  server.use(...handlers)
  const close = vi.fn()
  renderWithQuery(<ClusterForm onClose={close} />)

  await user.type(screen.getByLabelText('Name'), 'Shop')
  await user.type(screen.getByLabelText('ID'), 'shop')
  await user.type(
    screen.getByLabelText('Connection string'),
    'mongodb://u:p@db.example.com/',
  )
  await user.click(await screen.findByLabelText('Acme'))
  expect(screen.queryByLabelText('Allow a connection without TLS')).toBeNull()
  await user.click(screen.getByRole('button', { name: 'Save' }))

  await user.click(
    await screen.findByLabelText('Allow a connection without TLS'),
  )
  await user.click(screen.getByRole('button', { name: 'Save' }))
  await waitFor(() => expect(close).toHaveBeenCalled())
  expect(sent.map((b) => b.allow_no_tls)).toEqual([false, true])
  expect(sent[0]?.keep_password).toBe(false) // changed by default
  expect(sent[0]?.queries_only).toBe(false)
})

test('a database can be added without an admin user, for queries only', async () => {
  const user = userEvent.setup()
  const { handlers, sent } = clusterHandlers()
  server.use(...handlers)
  renderWithQuery(<ClusterForm onClose={vi.fn()} />)

  await user.click(screen.getByRole('radio', { name: /Queries only/ }))
  expect(screen.queryByLabelText(/Change this password/)).toBeNull()
  await user.type(screen.getByLabelText('Name'), 'Shop')
  await user.type(screen.getByLabelText('ID'), 'shop')
  await user.type(
    screen.getByLabelText('Read connection string'),
    'mongodb://r:p@db.example.com/',
  )
  await user.type(
    screen.getByLabelText('Write connection string (optional)'),
    'mongodb://w:p@db.example.com/',
  )
  await user.click(await screen.findByLabelText('Acme'))
  await user.click(screen.getByRole('button', { name: 'Save' }))

  await waitFor(() => expect(sent).toHaveLength(1))
  expect(sent[0]).toMatchObject({
    queries_only: true,
    keep_password: true,
    write_uri: 'mongodb://w:p@db.example.com/',
  })
})
