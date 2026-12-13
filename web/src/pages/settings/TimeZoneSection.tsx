import { useState } from 'react'
import { useMe } from '../../api/auth'
import { useSaveTimeZone } from '../../api/settings'
import { Alert } from '../../components/Alert'
import { Button } from '../../components/Button'
import { Field } from '../../components/Field'
import { Form, FormButtons } from '../../components/Form'
import { InfoBox } from '../../components/InfoBox'
import { Panel } from '../../components/Page'
import { Status } from '../../components/Status'

const zones = ['UTC', ...Intl.supportedValuesOf('timeZone')]

/** The zone that everybody sees times in. */
export function TimeZoneSection() {
  const saved = useMe().data?.time_zone ?? 'UTC'
  const save = useSaveTimeZone()
  const [zone, setZone] = useState(saved)
  return (
    <Panel>
      <h2>Time zone</h2>
      <InfoBox>
        Everybody sees times in this zone. Data and logs are always saved in
        UTC.
      </InfoBox>
      <Form onSubmit={() => save.mutate(zone)}>
        <Field label="Time zone">
          {(control) => (
            <select
              {...control}
              value={zone}
              onChange={(e) => setZone(e.target.value)}
            >
              {[...new Set([saved, ...zones])].map((z) => (
                <option key={z}>{z}</option>
              ))}
            </select>
          )}
        </Field>
        {save.error && <Alert>{save.error.message}</Alert>}
        <Status>{save.isSuccess && 'Saved.'}</Status>
        <FormButtons>
          <Button type="submit" disabled={save.isPending}>
            Save time zone
          </Button>
        </FormButtons>
      </Form>
    </Panel>
  )
}
