import { useState } from 'react'
import { useLocation } from 'react-router'
import { loginURL, usePasswordLogin } from '../../api/auth'
import type { LoginOption } from '../../api/setup'
import { Alert } from '../../components/Alert'
import { Button } from '../../components/Button'
import { CenteredCard } from '../../components/CenteredCard'
import { Field } from '../../components/Field'
import { Form } from '../../components/Form'
import { PasswordField } from '../../components/PasswordField'
import { Enroll } from './InvitePage'

type Props = {
  idps: LoginOption[]
  passwordLogin: boolean
  loginError?: string
}

export function LoginPage({ idps, passwordLogin, loginError }: Props) {
  const { pathname, search } = useLocation()
  const [enroll, setEnroll] = useState<string>()
  if (enroll !== undefined) return <Enroll token={enroll} />
  return (
    <CenteredCard
      title="Log in"
      alert={loginError === undefined ? undefined : <Alert>{loginError}</Alert>}
    >
      {idps.length > 0 && (
        <p>Use your company account to request and approve database access.</p>
      )}
      {idps.map((idp) => (
        <Button key={idp.id} href={loginURL(idp.id, pathname + search)}>
          Log in with {idp.name}
        </Button>
      ))}
      {passwordLogin && <PasswordForm onEnroll={setEnroll} />}
    </CenteredCard>
  )
}

function PasswordForm({ onEnroll }: { onEnroll: (token: string) => void }) {
  const login = usePasswordLogin()
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [code, setCode] = useState('')
  return (
    <Form
      onSubmit={() =>
        login.mutate(
          { email: email.trim(), password, code },
          {
            onSuccess: ({ enroll }) => enroll && onEnroll(enroll),
            onError: () => setCode(''),
          },
        )
      }
    >
      <Field label="Email">
        {(control) => (
          <input
            {...control}
            type="email"
            value={email}
            onChange={(e) => setEmail(e.target.value)}
            autoComplete="username"
            required
            maxLength={300}
          />
        )}
      </Field>
      <PasswordField
        label="Password"
        value={password}
        onChange={setPassword}
        autoComplete="current-password"
      />
      {/* Optional: the first admin has no app yet. */}
      <Field label="6-digit code" hint="Leave empty on your very first login.">
        {(control) => (
          <input
            {...control}
            value={code}
            onChange={(e) => setCode(e.target.value.replace(/\D/g, ''))}
            inputMode="numeric"
            autoComplete="one-time-code"
            pattern="[0-9]{6}"
            title="6 digits"
            maxLength={6}
          />
        )}
      </Field>
      {login.error && <Alert>{login.error.message}</Alert>}
      <Button type="submit" disabled={login.isPending}>
        Log in
      </Button>
    </Form>
  )
}
