import { useState } from 'react'
import { useLocation, useNavigate } from 'react-router'
import { useAcceptInvite, useOpenInvite } from '../../api/auth'
import { Alert } from '../../components/Alert'
import { Button } from '../../components/Button'
import { CenteredCard } from '../../components/CenteredCard'
import { CodeField } from '../../components/CodeField'
import { CopyField } from '../../components/CopyField'
import { Form } from '../../components/Form'
import { PasswordField } from '../../components/PasswordField'
import { QrCode } from '../profile/QrCode'

/** The page of an invite link. The token is after the "#". */
export function InvitePage() {
  const { hash } = useLocation()
  const navigate = useNavigate()
  return (
    <Enroll
      token={hash.slice(1)}
      onDone={() => void navigate('/', { replace: true })}
    />
  )
}

type Props = { token: string; onDone?: () => void }

/** Sets a new password and connects an authenticator app, then logs in. */
export function Enroll({ token, onDone }: Props) {
  const open = useOpenInvite()
  const accept = useAcceptInvite()
  const [password, setPassword] = useState('')
  const [code, setCode] = useState('')
  const app = open.data
  if (app === undefined) {
    return (
      <CenteredCard title="Set up your account">
        <p>
          Choose a password and connect an authenticator app on your phone, for
          example Microsoft Authenticator, Google Authenticator or 1Password.
        </p>
        {open.error && <Alert>{open.error.message}</Alert>}
        <Button disabled={open.isPending} onClick={() => open.mutate(token)}>
          Start
        </Button>
      </CenteredCard>
    )
  }
  return (
    <CenteredCard title="Set up your account">
      <Form
        onSubmit={() =>
          accept.mutate(
            { token, password, code },
            { onSuccess: onDone, onError: () => setCode('') },
          )
        }
      >
        <p>
          Your login is <strong>{app.email}</strong>. Scan this code with your
          authenticator app. It is shown only once. No camera? Enter the key by
          hand, or on a phone <a href={app.uri}>open the app directly</a>.
        </p>
        <QrCode value={app.uri} label="QR code with the key for your app" />
        <CopyField label="Key" value={app.secret} />
        <PasswordField
          label="New password"
          value={password}
          onChange={setPassword}
          autoComplete="new-password"
        />
        <CodeField
          value={code}
          onChange={setCode}
          hint="The code that the app shows now."
        />
        {accept.error && <Alert>{accept.error.message}</Alert>}
        <Button type="submit" disabled={accept.isPending}>
          Finish and log in
        </Button>
      </Form>
    </CenteredCard>
  )
}
