import { useState } from 'react'
import { useSaveTimeZone } from '../../api/settings'
import { Alert } from '../../components/Alert'
import { Button } from '../../components/Button'
import { Field } from '../../components/Field'
import { Form, FormButtons } from '../../components/Form'
import { InfoBox } from '../../components/InfoBox'
import { Panel } from '../../components/Page'
import { Status } from '../../components/Status'

const zones = ['UTC', ...Intl.supportedValuesOf('timeZone')]

/** The zone the server writes dates in. */
export function TimeZoneSection({ saved }: { saved: string }) {
  const save = useSaveTimeZone()
  const [zone, setZone] = useState(saved)
  return (
    <Panel>
      <h2>Time zone</h2>
      <InfoBox>
        The server writes dates in this zone: its logs, the monitoring page and
        dates inside the audit log. In the web app everybody sees times in the
        zone of their own browser. Data is always stored in UTC.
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
