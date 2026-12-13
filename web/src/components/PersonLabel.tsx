import type { Person } from '../api/requests'
import { Badge } from './Badge'

/** A person, marked clearly when their agent did it. */
export function PersonLabel({ person }: { person: Person }) {
  if (!person.agent) return person.email
  return (
    <>
      <Badge muted>Agent</Badge> {person.agent} of {person.email}
    </>
  )
}
