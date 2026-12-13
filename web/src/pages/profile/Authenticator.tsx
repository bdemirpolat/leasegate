import { useState } from 'react'
import {
  useConfirmAuthenticator,
  useStartAuthenticator,
  type NewAuthenticator,
} from '../../api/authenticator'
import { Alert } from '../../components/Alert'
import { Button } from '../../components/Button'
import { CodeField } from '../../components/CodeField'
import { CopyField } from '../../components/CopyField'
import { Form, FormButtons } from '../../components/Form'
import { QrCode } from './QrCode'

type StartProps = {
  connected: boolean
  onStarted: (app: NewAuthenticator) => void
}

/** Asks the server for a new key. Replacing an app needs a code from it. */
export function StartAuthenticator({ connected, onStarted }: StartProps) {
  const start = useStartAuthenticator()
  const [replacing, setReplacing] = useState(false)
  const [code, setCode] = useState('')
  if (connected && !replacing) {
    return (
      <>
        <p>An app is connected.</p>
        <FormButtons>
          <Button variant="secondary" onClick={() => setReplacing(true)}>
            Connect another app
          </Button>
        </FormButtons>
      </>
    )
  }
  return (
    <Form
      onSubmit={() =>
        start.mutate(code, { onSuccess: onStarted, onError: () => setCode('') })
      }
    >
      {connected && (
        <CodeField
          value={code}
          onChange={setCode}
          hint="From the app that is connected now. Lost it? Ask an admin to reset it."
        />
      )}
      {start.error && <Alert>{start.error.message}</Alert>}
      <FormButtons>
        <Button type="submit" disabled={start.isPending}>
          Connect app
        </Button>
        {connected && (
          <Button variant="secondary" onClick={() => setReplacing(false)}>
            Cancel
          </Button>
        )}
      </FormButtons>
    </Form>
  )
}

type ConfirmProps = { app: NewAuthenticator; onDone: () => void }

/** Shows the new key once. Its first code connects the app. */
export function ConfirmAuthenticator({ app, onDone }: ConfirmProps) {
  const confirm = useConfirmAuthenticator()
  const [code, setCode] = useState('')
  return (
    <Form
      onSubmit={() =>
        confirm.mutate(code, { onSuccess: onDone, onError: () => setCode('') })
      }
    >
      <p>
        Scan this code with your authenticator app. It is shown only once. No
        camera? Choose to enter the key by hand and use the key below, or on a
        phone <a href={app.uri}>open the app directly</a>.
      </p>
      <QrCode value={app.uri} label="QR code with the key for your app" />
      <CopyField label="Key" value={app.secret} />
      <CodeField
        value={code}
        onChange={setCode}
        hint="The code that the app shows now."
      />
      {confirm.error && <Alert>{confirm.error.message}</Alert>}
      <FormButtons>
        <Button type="submit" disabled={confirm.isPending}>
          Confirm
        </Button>
        <Button variant="secondary" onClick={onDone}>
          Cancel
        </Button>
      </FormButtons>
    </Form>
  )
}
