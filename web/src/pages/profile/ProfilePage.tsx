import { useState } from 'react'
import type { Me } from '../../api/auth'
import {
  useAuthenticator,
  type NewAuthenticator,
} from '../../api/authenticator'
import { Badge } from '../../components/Badge'
import { Loaded } from '../../components/Loaded'
import { Muted } from '../../components/Muted'
import { Page, Panel } from '../../components/Page'
import { AgentKeys } from './AgentKeys'
import { ChangePassword } from './ChangePassword'
import { ConfirmAuthenticator, StartAuthenticator } from './Authenticator'

export function ProfilePage({ me }: { me: Me }) {
  const authenticator = useAuthenticator()
  const [app, setApp] = useState<NewAuthenticator>()
  return (
    <Page title="Profile" narrow>
      <Panel>
        <div>
          <strong>{me.name || me.email}</strong>
          {me.is_admin && <Badge>Admin</Badge>}
          <Muted>
            {me.email} ({me.idp_id})
          </Muted>
        </div>
      </Panel>
      {me.idp_id === 'local' && (
        <Panel>
          <ChangePassword />
        </Panel>
      )}
      <Panel>
        <h2>Authenticator app</h2>
        <Muted>
          Some approvals need a 6-digit code from an app like Microsoft
          Authenticator, Google Authenticator or 1Password.
        </Muted>
        <Loaded query={authenticator}>
          {({ connected }) =>
            app ? (
              <ConfirmAuthenticator
                app={app}
                onDone={() => setApp(undefined)}
              />
            ) : (
              <StartAuthenticator connected={connected} onStarted={setApp} />
            )
          }
        </Loaded>
      </Panel>
      <Panel>
        <AgentKeys />
      </Panel>
    </Page>
  )
}
