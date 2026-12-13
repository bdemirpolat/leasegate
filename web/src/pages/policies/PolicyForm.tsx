import { useState } from 'react'
import type { Cluster } from '../../api/clusters'
import {
  groupHint,
  groupOptions,
  useGroupLabel,
  useGroups,
} from '../../api/groups'
import {
  accessLabels,
  policyUse,
  policyUseLabels,
  useSavePolicy,
  type Access,
  type Policy,
  type PolicyStep,
  type SavePolicyInput,
  type PolicyUse,
} from '../../api/policies'
import { Alert } from '../../components/Alert'
import { Button } from '../../components/Button'
import { Checkbox, Choices } from '../../components/Choices'
import { Dialog } from '../../components/Dialog'
import { Field } from '../../components/Field'
import { Form, FormButtons } from '../../components/Form'
import styles from './PolicyForm.module.css'
import { PolicyStory } from './PolicyStory'

type Props = {
  /** The policy to change, or undefined for a new one. */
  policy?: Policy
  clusters: Cluster[]
  onClose: () => void
}

const emptyStep: PolicyStep = {
  approvers: [],
  require_code: false,
  allow_agents: false,
}
const noGroups =
  'No groups yet. A group appears after a member has logged in once.'

export function PolicyForm({ policy, clusters, onClose }: Props) {
  const save = useSavePolicy(policy?.id)
  const groups = useGroups()
  const [clusterID, setClusterID] = useState(
    policy?.cluster_id ?? clusters[0]?.id ?? '',
  )
  const [name, setName] = useState(policy?.name ?? '')
  const [requesters, setRequesters] = useState(policy?.requesters ?? [])
  const [resources, setResources] = useState(policy?.resources.join('\n') ?? '')
  const [access, setAccess] = useState<Access>(policy?.access ?? 'read')
  const [minutes, setMinutes] = useState(String(policy?.max_minutes ?? 60))
  const [steps, setSteps] = useState(policy?.steps ?? [emptyStep])
  const [chosenUse, setUse] = useState<PolicyUse>(
    policy ? policyUse(policy) : '',
  )
  const cluster = clusters.find((c) => c.id === clusterID)
  const atlas = cluster?.kind === 'atlas'
  const uses: PolicyUse[] = atlas
    ? ['queries', 'query']
    : ['', 'queries', 'credential', 'query']
  const use = uses.includes(chosenUse) ? chosenUse : 'queries'
  const queries = use === 'queries'
  const agents = use === 'queries' ? '' : use
  const groupLabel = useGroupLabel()
  const options = groupOptions(
    groups.data,
    cluster?.allowed_idps ?? [],
    groupLabel,
  )
  const changeStep = (i: number, change: Partial<PolicyStep>) =>
    setSteps(steps.map((s, j) => (i === j ? { ...s, ...change } : s)))
  const complete =
    requesters.length > 0 && steps.every((s) => s.approvers.length > 0)

  const input: SavePolicyInput = {
    cluster_id: clusterID,
    name: name.trim(),
    requesters,
    resources: resources.split(/\s+/).filter(Boolean),
    access,
    // One query has no time to choose.
    max_minutes: queries ? 1 : Number(minutes),
    steps,
    agents,
    queries,
  }

  return (
    <Dialog
      title={policy ? `Edit ${policy.name}` : 'Add policy'}
      onClose={onClose}
      easyClose={false}
      wide
    >
      <Form onSubmit={() => save.mutate(input, { onSuccess: onClose })}>
        <div className={styles.layout}>
          <div className={styles.fields}>
            {!policy && (
              <Field label="Database">
                {(control) => (
                  <select
                    {...control}
                    value={clusterID}
                    onChange={(e) => {
                      setClusterID(e.target.value)
                      // Another database can allow other groups.
                      setRequesters([])
                      setSteps(steps.map((s) => ({ ...s, approvers: [] })))
                    }}
                  >
                    {clusters.map((c) => (
                      <option key={c.id} value={c.id}>
                        {c.name}
                      </option>
                    ))}
                  </select>
                )}
              </Field>
            )}
            <Field label="Name">
              {(control) => (
                <input
                  {...control}
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                  placeholder="Read orders"
                  required
                  maxLength={60}
                  autoComplete="off"
                />
              )}
            </Field>
            <Field
              label="Used by"
              hint={
                atlas
                  ? 'Atlas gives no temporary users, so only queries work here.'
                  : 'Agents never get access from a policy for people.'
              }
            >
              {(control) => (
                <select
                  {...control}
                  value={use}
                  onChange={(e) => setUse(e.target.value as PolicyUse)}
                >
                  {uses.map((value) => (
                    <option key={value} value={value}>
                      {policyUseLabels[value]}
                    </option>
                  ))}
                </select>
              )}
            </Field>
            <Choices
              label={agents ? 'Whose agents can ask' : 'Who can ask'}
              options={options}
              value={requesters}
              onChange={setRequesters}
              hint={groupHint}
              empty={noGroups}
            />
            <Field
              label="Collections"
              hint="One per line, as database.collection. Use database.* for all collections of a database."
            >
              {(control) => (
                <textarea
                  {...control}
                  value={resources}
                  onChange={(e) => setResources(e.target.value)}
                  placeholder={'shop.orders\nshop.coupons'}
                  rows={3}
                  required
                  spellCheck={false}
                />
              )}
            </Field>
            <div className={styles.columns}>
              <Field label="Access">
                {(control) => (
                  <select
                    {...control}
                    value={access}
                    onChange={(e) =>
                      setAccess(e.target.value === 'write' ? 'write' : 'read')
                    }
                  >
                    <option value="read">{accessLabels.read}</option>
                    <option
                      value="write"
                      disabled={cluster && !cluster.can_write}
                    >
                      {accessLabels.write}
                    </option>
                  </select>
                )}
              </Field>
              {!queries && (
                <Field label="Longest time in minutes">
                  {(control) => (
                    <input
                      {...control}
                      type="number"
                      value={minutes}
                      onChange={(e) => setMinutes(e.target.value)}
                      min={1}
                      max={1440}
                      required
                    />
                  )}
                </Field>
              )}
            </div>
            {steps.map((step, i) => (
              <div key={i} className={styles.step}>
                <Choices
                  label={`Approval step ${i + 1}`}
                  options={options}
                  value={step.approvers}
                  onChange={(approvers) => changeStep(i, { approvers })}
                  hint="One person of these groups must approve."
                  empty={noGroups}
                />
                <Checkbox
                  label="Ask for a 6-digit code"
                  checked={step.require_code}
                  disabled={step.allow_agents}
                  onChange={(require_code) => changeStep(i, { require_code })}
                />
                <Checkbox
                  label="Let the approvers’ agents approve (no code then)"
                  checked={step.allow_agents}
                  disabled={step.require_code}
                  onChange={(allow_agents) => changeStep(i, { allow_agents })}
                />
                {steps.length > 1 && (
                  <Button
                    variant="secondary"
                    aria-label={`Remove step ${i + 1}`}
                    onClick={() => setSteps(steps.filter((_, j) => j !== i))}
                  >
                    Remove step
                  </Button>
                )}
              </div>
            ))}
            <FormButtons>
              <Button
                variant="secondary"
                disabled={steps.length >= 10}
                onClick={() => setSteps([...steps, emptyStep])}
              >
                Add step
              </Button>
            </FormButtons>
          </div>
          <PolicyStory
            policy={input}
            clusterName={cluster?.name}
            groupLabel={groupLabel}
          />
        </div>
        {groups.error && <Alert>{groups.error.message}</Alert>}
        {save.error && <Alert>{save.error.message}</Alert>}
        <FormButtons>
          <Button type="submit" disabled={save.isPending || !complete}>
            Save
          </Button>
          <Button variant="secondary" onClick={onClose}>
            Cancel
          </Button>
        </FormButtons>
      </Form>
    </Dialog>
  )
}
