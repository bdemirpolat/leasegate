import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { http, HttpResponse } from 'msw'
import { expect, test, vi } from 'vitest'
import { renderWithQuery } from '../../test/render'
import { server } from '../../test/server'
import { PrivateFieldsForm } from './PrivateFieldsForm'

test('saves one collection per line', async () => {
  let sent: unknown
  server.use(
    http.put('/api/clusters/shop/private-fields', async ({ request }) => {
      sent = await request.json()
      return new HttpResponse(null, { status: 204 })
    }),
  )
  const user = userEvent.setup()
  const onClose = vi.fn()
  renderWithQuery(
    <PrivateFieldsForm
      cluster={{
        id: 'shop',
        name: 'Shop',
        allowed_idps: [],
        managers: [],
        no_tls: false,
        queries_only: false,
        can_write: true,
        sensitive: [],
        require_person: false,
        private_fields: [{ collection: 'shop.users', fields: ['email'] }],
      }}
      onClose={onClose}
    />,
  )
  await user.type(
    screen.getByLabelText('Private fields'),
    ', profile.phone\n\nshop.cards:number',
  )
  await user.click(screen.getByRole('button', { name: 'Save' }))

  await vi.waitFor(() => expect(onClose).toHaveBeenCalled())
  expect(sent).toEqual({
    private_fields: [
      { collection: 'shop.users', fields: ['email', 'profile.phone'] },
      { collection: 'shop.cards', fields: ['number'] },
    ],
  })
})
