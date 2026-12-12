import { useLocation } from 'react-router'
import { loginURL } from '../../api/auth'
import type { LoginOption } from '../../api/setup'
import { Alert } from '../../components/Alert'
import { Button } from '../../components/Button'
import { CenteredCard } from '../../components/CenteredCard'

type Props = {
  idps: LoginOption[]
  loginError?: string
}

export function LoginPage({ idps, loginError }: Props) {
  const { pathname, search } = useLocation()
  return (
    <CenteredCard
      title="Log in"
      alert={loginError === undefined ? undefined : <Alert>{loginError}</Alert>}
    >
      <p>Use your company account to request and approve database access.</p>
      {idps.map((idp) => (
        <Button key={idp.id} href={loginURL(idp.id, pathname + search)}>
          Log in with {idp.name}
        </Button>
      ))}
    </CenteredCard>
  )
}
