import { useState } from 'react'
import { useNavigate } from 'react-router'
import { useGroupLabel } from '../../api/groups'
import type { Policy } from '../../api/policies'
import { useCreateRequest, type Operation } from '../../api/requests'
import { Alert } from '../../components/Alert'
import { Button } from '../../components/Button'
import { Field } from '../../components/Field'
import { Form, FormButtons } from '../../components/Form'
import { InfoBox } from '../../components/InfoBox'

const examples: Record<Operation, string> = {
  find: '{ "filter": { "status": "open" } }',
  count: '{ "filter": {} }',
  aggregate: '{ "pipeline": [ { "$match": {} } ] }',
  insertMany: '{ "documents": [ { "name": "new" } ] }',
  updateMany: '{ "filter": {}, "update": { "$set": { "status": "done" } } }',
  deleteMany: '{ "filter": { "status": "old" } }',
}
const reads: Operation[] = ['find', 'count', 'aggregate']
const writes: Operation[] = ['insertMany', 'updateMany', 'deleteMany']

/** The arguments as an object, or undefined when the text is not one. */
function parse(text: string): Record<string, unknown> | undefined {
  try {
    const value: unknown = JSON.parse(text || '{}')
    return typeof value === 'object' && value !== null && !Array.isArray(value)
      ? { ...value }
      : undefined
  } catch {
    return undefined
  }
}

/** Asks to run one exact query. */
export function QueryForm({ policy }: { policy: Policy }) {
  const create = useCreateRequest()
  const groupLabel = useGroupLabel()
  const navigate = useNavigate()
  const exact = policy.resources.every((r) => !r.endsWith('.*'))
  const [target, setTarget] = useState(exact ? (policy.resources[0] ?? '') : '')
  const [operation, setOperation] = useState<Operation>('find')
  const [text, setText] = useState('')
  const [reason, setReason] = useState('')
  const [badJSON, setBadJSON] = useState(false)
  const [idempotencyKey, setKey] = useState(() => crypto.randomUUID())
  const operations = policy.access === 'write' ? [...reads, ...writes] : reads

  const submit = () => {
    const args = parse(text)
    setBadJSON(!args)
    if (!args) return
    const dot = target.indexOf('.')
    create.mutate(
      {
        input: {
          policy_id: policy.id,
          reason: reason.trim(),
          query: {
            ...args,
            operation,
            database: target.slice(0, dot),
            collection: target.slice(dot + 1),
          },
        },
        idempotencyKey,
      },
      {
        onSuccess: (r) => void navigate(`/requests/${r.id}`),
        // A changed query is a new request.
        onError: () => setKey(crypto.randomUUID()),
      },
    )
  }

  return (
    <Form onSubmit={submit}>
      <InfoBox>
        Your query goes to{' '}
        <strong>
          {policy.steps
            .map((s) => s.approvers.map(groupLabel).join(' or '))
            .join(', then to ')}
        </strong>
        . After the {policy.steps.length > 1 && 'last '}approval you run it,
        once. Only you see the result.
      </InfoBox>
      <Field
        label="Collection"
        hint={
          exact
            ? undefined
            : `As database.collection, from ${policy.resources.join(', ')}.`
        }
      >
        {(control) =>
          exact ? (
            <select
              {...control}
              value={target}
              onChange={(e) => setTarget(e.target.value)}
            >
              {policy.resources.map((r) => (
                <option key={r} value={r}>
                  {r}
                </option>
              ))}
            </select>
          ) : (
            <input
              {...control}
              value={target}
              onChange={(e) => setTarget(e.target.value.trim())}
              placeholder="shop.orders"
              required
              pattern="[^.]+\..+"
              title="database.collection"
              maxLength={263}
              autoComplete="off"
              spellCheck={false}
            />
          )
        }
      </Field>
      <Field label="Operation">
        {(control) => (
          <select
            {...control}
            value={operation}
            onChange={(e) => setOperation(e.target.value as Operation)}
          >
            {operations.map((o) => (
              <option key={o} value={o}>
                {o}
              </option>
            ))}
          </select>
        )}
      </Field>
      <Field
        label="Query (JSON)"
        hint='Extended JSON works, for example {"$oid": "..."}. A read returns at most 100 documents.'
      >
        {(control) => (
          <textarea
            {...control}
            value={text}
            onChange={(e) => setText(e.target.value)}
            placeholder={examples[operation]}
            rows={6}
            required
            maxLength={16000}
            spellCheck={false}
          />
        )}
      </Field>
      <Field label="Reason" hint="The approvers see this.">
        {(control) => (
          <textarea
            {...control}
            value={reason}
            onChange={(e) => setReason(e.target.value)}
            rows={3}
            maxLength={500}
            required
          />
        )}
      </Field>
      {badJSON && <Alert>The query is not a JSON object.</Alert>}
      {create.error && <Alert>{create.error.message}</Alert>}
      <FormButtons>
        <Button type="submit" disabled={create.isPending}>
          Send request
        </Button>
        <Button variant="secondary" to="/">
          Cancel
        </Button>
      </FormButtons>
    </Form>
  )
}
