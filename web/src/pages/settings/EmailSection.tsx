import { useState } from 'react'
import {
  useDeleteEmail,
  useEmailSettings,
  useSaveEmail,
  useTestEmail,
  type EmailSettings,
  type EmailTLS,
} from '../../api/settings'
import { Alert } from '../../components/Alert'
import { Button } from '../../components/Button'
import { ConfirmDialog } from '../../components/ConfirmDialog'
import { Field } from '../../components/Field'
import { Form, FormButtons } from '../../components/Form'
import { InfoBox } from '../../components/InfoBox'
import { Loaded } from '../../components/Loaded'
import { Muted } from '../../components/Muted'
import { Panel } from '../../components/Page'
import { Status } from '../../components/Status'

/** The mail server for notifications. */
export function EmailSection({ address }: { address: string }) {
  const settings = useEmailSettings()
  return (
    <Panel>
      <h2>Email</h2>
      <InfoBox>
        With a mail server, people also get their notifications by email, for
        example when a request waits for their approval. Without one they see
        them only in leasegate. No email holds a password.
      </InfoBox>
      <Loaded query={settings}>
        {(data) => (
          // The key empties the form after "Turn off".
          <EmailForm
            key={String(data.configured)}
            settings={data}
            address={address}
          />
        )}
      </Loaded>
    </Panel>
  )
}

type Props = {
  settings: EmailSettings
  /** The admin's own email, offered for the test email. */
  address: string
}

function EmailForm({ settings, address }: Props) {
  const save = useSaveEmail()
  const test = useTestEmail()
  const remove = useDeleteEmail()
  const [confirming, setConfirming] = useState(false)
  // null: the test email dialog is closed.
  const [testTo, setTestTo] = useState<string | null>(null)
  const [host, setHost] = useState(settings.host)
  const [port, setPort] = useState(String(settings.port || 587))
  const [tls, setTLS] = useState<EmailTLS>(settings.tls || 'starttls')
  const [username, setUsername] = useState(settings.username)
  const [password, setPassword] = useState('')
  const [from, setFrom] = useState(settings.from)

  const submit = () => {
    test.reset()
    save.mutate(
      {
        host: host.trim(),
        port: Number(port),
        tls,
        username: username.trim(),
        password,
        from: from.trim(),
      },
      { onSuccess: () => setPassword('') },
    )
  }

  return (
    <>
      <Form onSubmit={submit}>
        <Muted>{settings.configured ? 'Email is on.' : 'Email is off.'}</Muted>
        <Field label="Mail server">
          {(control) => (
            <input
              {...control}
              value={host}
              onChange={(e) => setHost(e.target.value)}
              placeholder="smtp.example.com"
              required
              maxLength={253}
              autoComplete="off"
              spellCheck={false}
            />
          )}
        </Field>
        <Field label="Encryption">
          {(control) => (
            <select
              {...control}
              value={tls}
              onChange={(e) => setTLS(e.target.value as EmailTLS)}
            >
              <option value="starttls">STARTTLS (usual on port 587)</option>
              <option value="tls">TLS (usual on port 465)</option>
              <option value="none">
                None (only a server on this computer)
              </option>
            </select>
          )}
        </Field>
        <Field label="Port">
          {(control) => (
            <input
              {...control}
              type="number"
              value={port}
              onChange={(e) => setPort(e.target.value)}
              required
              min={1}
              max={65535}
            />
          )}
        </Field>
        <Field label="User name" hint="Leave empty if the server needs none.">
          {(control) => (
            <input
              {...control}
              value={username}
              onChange={(e) => setUsername(e.target.value)}
              maxLength={300}
              autoComplete="off"
              spellCheck={false}
            />
          )}
        </Field>
        <Field
          label="Password"
          hint={
            settings.has_password
              ? 'Leave empty to keep the current one.'
              : 'Stored encrypted.'
          }
        >
          {(control) => (
            <input
              {...control}
              type="password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              maxLength={1000}
              autoComplete="new-password"
            />
          )}
        </Field>
        <Field label="Sender">
          {(control) => (
            <input
              {...control}
              value={from}
              onChange={(e) => setFrom(e.target.value)}
              placeholder="leasegate <jit@example.com>"
              required
              maxLength={300}
              autoComplete="off"
              spellCheck={false}
            />
          )}
        </Field>
        {save.error && <Alert>{save.error.message}</Alert>}
        <Status>
          {test.isSuccess
            ? `Test email sent to ${test.variables}.`
            : save.isSuccess && 'Saved.'}
        </Status>
        <FormButtons>
          <Button type="submit" disabled={save.isPending}>
            Save email
          </Button>
          {settings.configured && (
            <>
              <Button
                variant="secondary"
                onClick={() => {
                  test.reset()
                  setTestTo(address)
                }}
              >
                Send test email
              </Button>
              <Button variant="secondary" onClick={() => setConfirming(true)}>
                Turn off
              </Button>
            </>
          )}
        </FormButtons>
        {settings.configured && (
          <Muted>The test email uses the saved settings.</Muted>
        )}
      </Form>
      {testTo !== null && (
        <ConfirmDialog
          title="Send test email"
          confirmLabel={test.isPending ? 'Sending…' : 'Send'}
          variant="primary"
          change={test}
          input={testTo.trim()}
          onClose={() => setTestTo(null)}
        >
          <Field label="Send to">
            {(control) => (
              <input
                {...control}
                type="email"
                value={testTo}
                onChange={(e) => setTestTo(e.target.value)}
                placeholder={address}
                required
                maxLength={320}
              />
            )}
          </Field>
        </ConfirmDialog>
      )}
      {confirming && (
        <ConfirmDialog
          title="Turn off email?"
          confirmLabel="Turn off"
          change={remove}
          input={undefined}
          onClose={() => setConfirming(false)}
        >
          <p>
            The settings and the password for {settings.host} are deleted.
            Emails that wait are not sent.
          </p>
        </ConfirmDialog>
      )}
    </>
  )
}
