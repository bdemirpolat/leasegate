import { useState } from 'react'
import {
  useResultSettings,
  useSaveResultSettings,
  type ResultSettings,
} from '../../api/settings'
import { Alert } from '../../components/Alert'
import { Button } from '../../components/Button'
import { Field } from '../../components/Field'
import { Form, FormButtons } from '../../components/Form'
import { Loaded } from '../../components/Loaded'
import { InfoBox } from '../../components/InfoBox'
import { Panel } from '../../components/Page'
import { Status } from '../../components/Status'

const choices = [
  [5, '5 minutes'],
  [15, '15 minutes'],
  [30, '30 minutes'],
  [60, '1 hour'],
  [240, '4 hours'],
  [1440, '24 hours'],
] as const

/** How long the result of an approved query is kept. */
export function ResultsSection() {
  const settings = useResultSettings()
  return (
    <Panel>
      <h2>Query results</h2>
      <InfoBox>
        The result of an approved query can hold data of your database. Only the
        person who asked sees it. It is stored encrypted and deleted after this
        time.
      </InfoBox>
      <Loaded query={settings}>
        {(data) => <ResultsForm settings={data} />}
      </Loaded>
    </Panel>
  )
}

function ResultsForm({ settings }: { settings: ResultSettings }) {
  const save = useSaveResultSettings()
  const [minutes, setMinutes] = useState(settings.minutes)
  return (
    <Form onSubmit={() => save.mutate({ minutes })}>
      <Field label="Keep results for" hint="Counts for queries that run later.">
        {(control) => (
          <select
            {...control}
            value={minutes}
            onChange={(e) => setMinutes(Number(e.target.value))}
          >
            {choices.map(([value, label]) => (
              <option key={value} value={value}>
                {label}
              </option>
            ))}
          </select>
        )}
      </Field>
      {save.error && <Alert>{save.error.message}</Alert>}
      <Status>{save.isSuccess && 'Saved.'}</Status>
      <FormButtons>
        <Button type="submit" disabled={save.isPending}>
          Save results
        </Button>
      </FormButtons>
    </Form>
  )
}
