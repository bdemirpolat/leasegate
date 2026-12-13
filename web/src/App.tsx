import { useLocation } from 'react-router'
import { useMe } from './api/auth'
import { useSetupStatus } from './api/setup'
import { Alert } from './components/Alert'
import { Button } from './components/Button'
import { CenteredCard } from './components/CenteredCard'
import { InvitePage } from './pages/login/InvitePage'
import { LoginPage } from './pages/login/LoginPage'
import { RepairPage } from './pages/repair/RepairPage'
import { SetupPage } from './pages/setup/SetupPage'
import { Pages } from './routes'

type Props = {
  /** Message for a failed login, from the redirect back to the app. */
  loginError?: string
}

/** Setup first, then login, then the pages. */
export function App({ loginError }: Props) {
  const setup = useSetupStatus()
  const me = useMe()
  const { pathname } = useLocation()

  if (setup.isPending || me.isPending) return null // a blank frame for a few ms, no layout jump
  if (setup.isError || me.isError) {
    const error = setup.error ?? me.error
    return (
      <CenteredCard title="Something went wrong">
        <Alert>{error?.message}</Alert>
        <Button
          variant="secondary"
          onClick={() => {
            void setup.refetch()
            void me.refetch()
          }}
        >
          Try again
        </Button>
      </CenteredCard>
    )
  }
  if (!setup.data.completed)
    return <SetupPage status={setup.data} loginError={loginError} />
  if (pathname === '/repair') return <RepairPage idps={setup.data.idps} />
  if (pathname === '/invite') return <InvitePage />
  if (me.data === null)
    return (
      <LoginPage
        idps={setup.data.idps}
        passwordLogin={setup.data.password_login}
        loginError={loginError}
      />
    )
  return (
    <Pages
      me={me.data}
      redirectBase={setup.data.redirect_base}
      passwordLogin={setup.data.password_login}
    />
  )
}
