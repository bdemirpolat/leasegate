import { useState } from 'react'
import { useSetDebug, type SystemSettings } from '../../api/settings'
import { Alert } from '../../components/Alert'
import { Button } from '../../components/Button'
import { CopyField } from '../../components/CopyField'
import { Field } from '../../components/Field'
import { Form, FormButtons } from '../../components/Form'
import { Muted } from '../../components/Muted'
import { Panel } from '../../components/Page'
import { formatTime } from '../../lib/time'

/** Debug mode, and how to limit the size of the logs. */
export function LogsSection({ settings }: { settings: SystemSettings }) {
  const setDebug = useSetDebug()
  const [hours, setHours] = useState(1)
  const locked = settings.log_level_env !== ''
  return (
    <Panel>
      <h2>Logs</h2>
      <Form onSubmit={() => setDebug.mutate(hours)}>
        <Muted>
          {locked
            ? `LEASEGATE_LOG_LEVEL=${settings.log_level_env} is set on the server, so it decides. Remove it to use debug mode here.`
            : settings.debug_until
              ? `Debug mode is on until ${formatTime(settings.debug_until)}.`
              : 'Debug mode is off.'}
        </Muted>
        <Field
          label="Debug mode for"
          hint="Logs every request and every call to other systems. No passwords, tokens or codes. It turns itself off."
        >
          {(control) => (
            <select
              {...control}
              value={hours}
              disabled={locked}
              onChange={(e) => setHours(Number(e.target.value))}
            >
              <option value={1}>1 hour</option>
              <option value={8}>8 hours</option>
              <option value={24}>24 hours</option>
            </select>
          )}
        </Field>
        {setDebug.error && <Alert>{setDebug.error.message}</Alert>}
        <FormButtons>
          <Button type="submit" disabled={locked || setDebug.isPending}>
            Turn on
          </Button>
          {settings.debug_until && !locked && (
            <Button
              variant="secondary"
              onClick={() => setDebug.mutate(0)}
              disabled={setDebug.isPending}
            >
              Turn off
            </Button>
          )}
        </FormButtons>
      </Form>
      <Muted>
        With Docker's default settings, logs grow with no limit. Set a limit
        where the server starts. These options keep at most 256 MB.
      </Muted>
      <CopyField
        label="docker run options"
        value="--log-driver local --log-opt max-size=64m --log-opt max-file=4"
      />
      <CopyField
        label="Docker Compose, for each service"
        value={
          'logging:\n  driver: local\n  options:\n    max-size: 64m\n    max-file: "4"'
        }
      />
      <CopyField
        label="systemd, in /etc/systemd/journald.conf"
        value="SystemMaxUse=256M"
      />
      <CopyField
        label="Kubernetes, in the kubelet configuration"
        value={'containerLogMaxSize: 64Mi\ncontainerLogMaxFiles: 4'}
      />
    </Panel>
  )
}
