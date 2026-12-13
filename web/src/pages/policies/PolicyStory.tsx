import type { ReactNode } from 'react'
import { anyGroup } from '../../api/groups'
import type { SavePolicyInput } from '../../api/policies'
import { Muted } from '../../components/Muted'
import styles from './PolicyStory.module.css'

type Props = {
  policy: SavePolicyInput
  clusterName?: string
  groupLabel?: (id: string) => string
}

/** Tells what will happen with a policy, from the question to the removed user. */
export function PolicyStory({
  policy: p,
  clusterName,
  groupLabel = (id) => id,
}: Props) {
  const write = p.access === 'write'
  const time = <Value>{p.max_minutes > 0 && `${p.max_minutes} min`}</Value>
  return (
    <aside className={styles.story} aria-labelledby="policy-story">
      <h3 id="policy-story">How it will work</h3>
      <ol className={styles.steps}>
        <li>
          <p>
            {p.agents ? 'An agent of someone in' : 'Someone in'}{' '}
            <Value>{anyGroup(p.requesters, groupLabel)}</Value>{' '}
            {p.queries ? 'writes one exact query for' : 'asks for access to'}{' '}
            <Value>{clusterName}</Value> and writes a reason.
          </p>
          <Muted>
            They can choose only from{' '}
            <Value>{p.resources.map(collections).join(', ')}</Value>,{' '}
            {write ? 'to read or to read and write' : 'only to read'}
            {!p.queries && <>, for at most {time}</>}.
          </Muted>
        </li>
        {p.steps.map((step, i) => (
          // oxlint-disable-next-line react/no-array-index-key -- steps have no ID
          <li key={i}>
            <p>
              {i === 0 ? 'The request goes to' : 'After that, it goes to'}{' '}
              <Value>{anyGroup(step.approvers, groupLabel)}</Value>. One person
              must approve
              {step.require_code && ' with a 6-digit code'}.
              {step.allow_agents &&
                ' An approver can also let their agent do this for read access.'}
            </p>
          </li>
        ))}
        {p.queries ? (
          <li>
            <p>
              After the {p.steps.length > 1 && 'last '}approval, leasegate runs
              the query by itself, once.
            </p>
            <Muted>
              Only the person who asked sees the result, and it is deleted after
              a short time. Nobody gets a password.
            </Muted>
          </li>
        ) : p.agents === 'query' ? (
          <li>
            <p>
              The agent sends queries to leasegate and never gets a password.
              The time starts at its first query.
            </p>
            <Muted>
              A read returns at most 100 documents. All reads of one request
              share at most <Value>{p.max_read_documents}</Value> documents and{' '}
              <Value>{p.max_read_mb}</Value> MB.
              {write && (
                <>
                  {' '}
                  Every write waits until a person who approves for this policy
                  approves it. One write changes at most{' '}
                  <Value>{p.max_write_documents}</Value> documents, and only
                  those that matched when the agent asked.
                </>
              )}
            </Muted>
          </li>
        ) : (
          <li>
            <p>
              After the {p.steps.length > 1 && 'last '}approval, the{' '}
              {p.agents ? 'agent' : 'person who asked'} takes the access within
              24 hours.
            </p>
            <Muted>
              leasegate makes a temporary MongoDB user. It can{' '}
              {write ? 'use' : 'read'} the chosen collections and nothing else.
            </Muted>
          </li>
        )}
        {!p.queries && (
          <li>
            {p.agents === 'query' ? (
              <p>When the time is over, at most {time}, no more queries run.</p>
            ) : (
              <>
                <p>
                  When the time is over, at most {time}, the user is removed.
                </p>
                <Muted>Open connections stop working too.</Muted>
              </>
            )}
          </li>
        )}
      </ol>
      <Muted>
        If anyone rejects, the request ends and nobody gets access. Nobody can
        approve their own request, or two steps of the same request.
      </Muted>
    </aside>
  )
}

/** A value from the form, or a gap that shows it is still missing. */
function Value({ children }: { children: ReactNode }) {
  return children ? (
    <strong>{children}</strong>
  ) : (
    <span className={styles.missing}>...</span>
  )
}

function collections(resource: string): string {
  return resource.endsWith('.*')
    ? `all collections of ${resource.slice(0, -2)}`
    : resource
}
