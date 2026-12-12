import { useState, type FormEvent } from 'react'
import { loginURL } from '../../api/auth'
import { ApiError } from '../../api/client'
import { useSetupIdP } from '../../api/idps'
import { useVerifySetupToken, type SetupStatus } from '../../api/setup'
import { Alert } from '../../components/Alert'
import { Button } from '../../components/Button'
import { CenteredCard } from '../../components/CenteredCard'
import { Field } from '../../components/Field'
import { IdPForm } from '../../components/IdPForm'
import styles from './SetupPage.module.css'

type Props = {
  status: SetupStatus
  loginError?: string
}

/** First run: prove access with the setup token, connect the IdP, log in as the first admin. */
export function SetupPage({ status, loginError }: Props) {
  const [tokenOK, setTokenOK] = useState(false)
  const [idpID, setIdPID] = useState<string>() // set when the IdP is saved
  const alert =
    loginError === undefined ? undefined : <Alert>{loginError}</Alert>

  if (!tokenOK) {
    return (
      <CenteredCard title="Set up leasegate" alert={alert}>
        <TokenStep onDone={() => setTokenOK(true)} />
      </CenteredCard>
    )
  }
  if (idpID === undefined) {
    return (
      <CenteredCard title="Connect your identity provider" alert={alert}>
        <IdPStep status={status} onDone={setIdPID} />
      </CenteredCard>
    )
  }
  return (
    <CenteredCard title="Log in to finish setup" alert={alert}>
      <p>
        Log in with your company account. You will be the first leasegate admin,
        and setup is finished.
      </p>
      <Button href={loginURL(idpID)}>Log in</Button>
    </CenteredCard>
  )
}

function TokenStep({ onDone }: { onDone: () => void }) {
  const [token, setToken] = useState('')
  const verify = useVerifySetupToken()

  function submit(e: FormEvent) {
    e.preventDefault()
    verify.mutate(token.trim(), { onSuccess: onDone })
  }

  return (
    <form className={styles.form} onSubmit={submit}>
      <p>
        Enter the setup token. The server writes it to its log when it starts.
      </p>
      {verify.error && <Alert>{verify.error.message}</Alert>}
      <Field label="Setup token">
        {(control) => (
          <input
            {...control}
            value={token}
            onChange={(e) => setToken(e.target.value)}
            required
            maxLength={100}
            autoComplete="off"
            spellCheck={false}
            autoFocus
          />
        )}
      </Field>
      <Button type="submit" disabled={verify.isPending}>
        Continue
      </Button>
    </form>
  )
}

function IdPStep({
  status,
  onDone,
}: {
  status: SetupStatus
  onDone: (idpID: string) => void
}) {
  const save = useSetupIdP()
  return (
    <>
      <p>
        Register leasegate as an app in your identity provider, then enter its
        details here. You can add more identity providers after setup.
      </p>
      <IdPForm
        redirectBase={status.redirect_base}
        error={
          save.error instanceof ApiError && save.error.status === 401 ? (
            <>
              {save.error.message}{' '}
              <button
                type="button"
                className={styles.linkButton}
                onClick={() => location.reload()}
              >
                Enter the token again
              </button>
            </>
          ) : (
            save.error?.message
          )
        }
        pending={save.isPending}
        submitLabel="Save and continue"
        onSubmit={(input) =>
          save.mutate(input, { onSuccess: () => onDone(input.id) })
        }
      />
    </>
  )
}
