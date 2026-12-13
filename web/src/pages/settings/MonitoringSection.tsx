import { useState } from 'react'
import {
  useMonitoringSettings,
  useNewMonitorPassword,
  useSaveMonitoring,
  type MonitoringSettings,
} from '../../api/settings'
import { Alert } from '../../components/Alert'
import { Button } from '../../components/Button'
import { Checkbox } from '../../components/Choices'
import { ConfirmDialog } from '../../components/ConfirmDialog'
import { CopyField } from '../../components/CopyField'
import { Form, FormButtons } from '../../components/Form'
import { InfoBox } from '../../components/InfoBox'
import { Loaded } from '../../components/Loaded'
import { Muted } from '../../components/Muted'
import { Panel } from '../../components/Page'
import { Status } from '../../components/Status'

/** The monitoring page and the metrics for Prometheus. */
export function MonitoringSection() {
  const settings = useMonitoringSettings()
  return (
    <Panel>
      <h2>Monitoring and Prometheus</h2>
      <InfoBox>
        A status page and metrics on their own port, with their own password.
        They work when login is broken. They hold numbers only: no people, no
        queries, no secrets.
      </InfoBox>
      <Loaded query={settings}>
        {(data) => <MonitoringForm settings={data} />}
      </Loaded>
    </Panel>
  )
}

function MonitoringForm({ settings }: { settings: MonitoringSettings }) {
  const save = useSaveMonitoring()
  const renew = useNewMonitorPassword()
  const [confirming, setConfirming] = useState(false)
  const [page, setPage] = useState(settings.page_on)
  const [metrics, setMetrics] = useState(settings.metrics_on)
  const password = renew.data?.password || save.data?.password

  return (
    <>
      <Form
        onSubmit={() => {
          renew.reset()
          save.mutate({ page_on: page, metrics_on: metrics })
        }}
      >
        <Checkbox label="Monitoring page" checked={page} onChange={setPage} />
        <Checkbox
          label="Metrics for Prometheus, at /metrics"
          checked={metrics}
          onChange={setMetrics}
        />
        <Muted>
          The server listens on {settings.listen} (LEASEGATE_MONITOR_LISTEN). It
          has no HTTPS, so keep this port inside your private network.
        </Muted>
        <Muted>
          To sign in there, use the user name <strong>admin</strong> and the
          monitoring password. Any other user name works too.
        </Muted>
        {save.error && <Alert>{save.error.message}</Alert>}
        <Status>{save.isSuccess && !password && 'Saved.'}</Status>
        <FormButtons>
          <Button type="submit" disabled={save.isPending}>
            Save monitoring
          </Button>
          {settings.has_password && (
            <Button variant="secondary" onClick={() => setConfirming(true)}>
              New password
            </Button>
          )}
        </FormButtons>
      </Form>
      {password && (
        <CopyField
          label="Password of the monitoring port"
          value={password}
          hint="User name: admin. Copy the password now. It is not shown again."
        />
      )}
      {confirming && (
        <ConfirmDialog
          title="Make a new monitoring password?"
          confirmLabel="Make new password"
          change={renew}
          input={undefined}
          onClose={() => setConfirming(false)}
        >
          <p>
            The old password stops working. Prometheus and people who use it
            need the new one.
          </p>
        </ConfirmDialog>
      )}
    </>
  )
}
