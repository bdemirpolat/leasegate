import { useState } from 'react'
import {
  useMonitoringSettings,
  useSaveOTel,
  useTestOTel,
  type MonitoringSettings,
} from '../../api/settings'
import { Alert } from '../../components/Alert'
import { Button } from '../../components/Button'
import { Checkbox } from '../../components/Choices'
import { Field } from '../../components/Field'
import { Form, FormButtons } from '../../components/Form'
import { InfoBox } from '../../components/InfoBox'
import { Loaded } from '../../components/Loaded'
import { Muted } from '../../components/Muted'
import { Panel } from '../../components/Page'

/** Sending metrics and traces to an OpenTelemetry collector. */
export function OTelSection() {
  const settings = useMonitoringSettings()
  return (
    <Panel>
      <h2>OpenTelemetry</h2>
      <InfoBox>
        Sends metrics and traces to your collector with OTLP over HTTP. A trace
        shows the steps of one request and how long each took. No people, no
        queries, no secrets are sent.
      </InfoBox>
      <Loaded query={settings}>
        {(data) => <OTelForm settings={data.otel} />}
      </Loaded>
    </Panel>
  )
}

function OTelForm({ settings }: { settings: MonitoringSettings['otel'] }) {
  const save = useSaveOTel()
  const test = useTestOTel()
  const [on, setOn] = useState(settings.on)
  const [endpoint, setEndpoint] = useState(settings.endpoint)
  const [headers, setHeaders] = useState('')
  const [removeHeaders, setRemoveHeaders] = useState(false)
  const [metrics, setMetrics] = useState(settings.metrics)
  const [traces, setTraces] = useState(settings.traces)
  const [sample, setSample] = useState(String(settings.sample_percent))
  const error = save.error ?? test.error
  const input = () => ({
    on,
    endpoint: endpoint.trim(),
    headers,
    remove_headers: removeHeaders,
    metrics,
    traces,
    sample_percent: Number(sample),
  })

  return (
    <Form
      onSubmit={() => {
        test.reset()
        save.mutate(input(), {
          onSuccess: () => {
            setHeaders('')
            setRemoveHeaders(false)
          },
        })
      }}
    >
      <Checkbox label="Send to a collector" checked={on} onChange={setOn} />
      <Field
        label="Collector address"
        hint="https, or http inside your private network."
      >
        {(control) => (
          <input
            {...control}
            type="url"
            value={endpoint}
            onChange={(e) => setEndpoint(e.target.value)}
            placeholder="https://collector.example.com:4318"
            required={on}
            maxLength={500}
            autoComplete="off"
            spellCheck={false}
          />
        )}
      </Field>
      <Field
        label="Headers"
        hint={
          settings.has_headers
            ? 'Stored encrypted. Leave empty to keep them.'
            : 'One on each line, for example an API key. Stored encrypted.'
        }
      >
        {(control) => (
          <textarea
            {...control}
            value={headers}
            onChange={(e) => setHeaders(e.target.value)}
            placeholder="Authorization: your-key"
            rows={2}
            maxLength={4000}
            autoComplete="off"
            spellCheck={false}
          />
        )}
      </Field>
      {settings.has_headers && (
        <Checkbox
          label="Remove the stored headers"
          checked={removeHeaders}
          onChange={setRemoveHeaders}
        />
      )}
      <Checkbox label="Metrics" checked={metrics} onChange={setMetrics} />
      <Checkbox label="Traces" checked={traces} onChange={setTraces} />
      <Field label="Share of requests that are traced (%)">
        {(control) => (
          <input
            {...control}
            type="number"
            value={sample}
            onChange={(e) => setSample(e.target.value)}
            required
            min={1}
            max={100}
            disabled={!traces}
          />
        )}
      </Field>
      {error && <Alert>{error.message}</Alert>}
      <div role="status">
        {test.isSuccess ? (
          <Muted>The collector accepted the test data.</Muted>
        ) : (
          save.isSuccess && <Muted>Saved.</Muted>
        )}
      </div>
      <FormButtons>
        <Button type="submit" disabled={save.isPending}>
          Save OpenTelemetry
        </Button>
        <Button
          variant="secondary"
          onClick={() => {
            save.reset()
            test.mutate(input())
          }}
          disabled={test.isPending || endpoint.trim() === ''}
        >
          {test.isPending ? 'Sending…' : 'Send test data'}
        </Button>
      </FormButtons>
    </Form>
  )
}
