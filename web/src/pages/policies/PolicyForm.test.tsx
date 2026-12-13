import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { http, HttpResponse } from 'msw'
import { expect, test } from 'vitest'
import { renderWithQuery } from '../../test/render'
import { server } from '../../test/server'
import { PolicyForm } from './PolicyForm'

test('warns that a temporary user of an agent has no limits', async () => {
  server.use(http.get('/api/groups', () => HttpResponse.json([])))
  const user = userEvent.setup()
  renderWithQuery(<PolicyForm clusters={[]} onClose={() => {}} />)
  expect(screen.queryByRole('note')).toBeNull()
  await user.selectOptions(screen.getByLabelText('Used by'), 'credential')
  expect(screen.getByRole('note').textContent).toContain('no write limit')
})
