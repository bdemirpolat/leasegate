import { render, screen } from '@testing-library/react'
import { expect, test } from 'vitest'
import type { SavePolicyInput } from '../../api/policies'
import { PolicyStory } from './PolicyStory'

const empty: SavePolicyInput = {
  cluster_id: 'shop',
  name: '',
  requesters: [],
  resources: [],
  access: 'read',
  max_minutes: 60,
  steps: [{ approvers: [], require_code: false, allow_agents: false }],
}

const story = () =>
  screen.getAllByRole('listitem').map((li) => li.textContent ?? '')

test('tells every approval step in order', () => {
  render(
    <PolicyStory
      clusterName="Shop production"
      policy={{
        ...empty,
        requesters: ['acme/developers'],
        resources: ['shop.orders', 'logs.*'],
        access: 'write',
        steps: [
          {
            approvers: ['acme/team-leads'],
            require_code: false,
            allow_agents: false,
          },
          {
            approvers: ['acme/dba', 'acme/hr'],
            require_code: true,
            allow_agents: false,
          },
        ],
      }}
    />,
  )
  const [ask, first, second, take, end] = story()
  expect(ask).toContain('Someone in acme/developers asks for access to Shop')
  expect(ask).toContain('from shop.orders, all collections of logs, to read or')
  expect(first).toBe(
    'The request goes to acme/team-leads. One person must approve.',
  )
  expect(second).toBe(
    'After that, it goes to acme/dba or acme/hr. One person must approve with a 6-digit code.',
  )
  expect(take).toContain('After the last approval')
  expect(end).toContain('at most 60 min')
})

test('shows gaps for what is not filled in yet', () => {
  render(<PolicyStory policy={empty} />)
  const [ask] = story()
  expect(ask).toContain('Someone in ... asks for access to ...')
  expect(ask).toContain('only to read')
})

test('tells how much one write of an agent may change', () => {
  render(
    <PolicyStory
      policy={{
        ...empty,
        agents: 'query',
        access: 'write',
        max_write_documents: 25,
        max_read_documents: 500,
        max_read_mb: 2,
      }}
    />,
  )
  expect(story().join(' ')).toContain('One write changes at most 25 documents')
  expect(story().join(' ')).toContain('at most 500 documents and 2 MB')
})
