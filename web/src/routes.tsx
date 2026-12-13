import { Route, Routes } from 'react-router'
import type { Me } from './api/auth'
import { useClusters } from './api/clusters'
import { Layout } from './components/Layout'
import { Muted } from './components/Muted'
import { Page } from './components/Page'
import { ActivityPage } from './pages/activity/ActivityPage'
import { AuditPage } from './pages/audit/AuditPage'
import { ClustersPage } from './pages/clusters/ClustersPage'
import { GroupsPage } from './pages/groups/GroupsPage'
import { IdPsPage } from './pages/idps/IdPsPage'
import { NotificationsPage } from './pages/notifications/NotificationsPage'
import { PoliciesPage } from './pages/policies/PoliciesPage'
import { ProfilePage } from './pages/profile/ProfilePage'
import { HistoryPage } from './pages/requests/HistoryPage'
import { NewRequestPage } from './pages/requests/NewRequestPage'
import { RequestPage } from './pages/requests/RequestPage'
import { RequestsPage } from './pages/requests/RequestsPage'
import { SettingsPage } from './pages/settings/SettingsPage'
import { UsersPage } from './pages/users/UsersPage'

type Props = { me: Me; redirectBase: string; passwordLogin: boolean }

/** All pages of a logged-in user. The server checks the rights again. */
export function Pages({ me, redirectBase, passwordLogin }: Props) {
  const clusters = useClusters()
  const manages = me.is_admin || (clusters.data?.length ?? 0) > 0
  return (
    <Routes>
      <Route element={<Layout me={me} manages={manages} />}>
        <Route index element={<RequestsPage manages={manages} />} />
        <Route path="requests/new" element={<NewRequestPage />} />
        <Route path="requests/:id" element={<RequestPage />} />
        <Route path="notifications" element={<NotificationsPage />} />
        <Route path="profile" element={<ProfilePage me={me} />} />
        {me.can_see_history && (
          <>
            <Route path="activity" element={<ActivityPage />} />
            <Route
              path="history"
              element={<HistoryPage owner={!!me.is_owner} />}
            />
          </>
        )}
        {manages && (
          <>
            <Route
              path="databases"
              element={<ClustersPage admin={me.is_admin} />}
            />
            <Route path="policies" element={<PoliciesPage />} />
            <Route path="audit" element={<AuditPage />} />
          </>
        )}
        {me.is_admin && (
          <>
            <Route path="groups" element={<GroupsPage />} />
            <Route
              path="users"
              element={
                <UsersPage ownID={me.id} passwordLogin={passwordLogin} />
              }
            />
            <Route
              path="settings"
              element={<SettingsPage address={me.email} />}
            />
            <Route
              path="identity-providers"
              element={
                <IdPsPage ownID={me.idp_id} redirectBase={redirectBase} />
              }
            />
          </>
        )}
        <Route
          path="*"
          element={
            <Page title="Page not found">
              <Muted>This page does not exist, or you may not open it.</Muted>
            </Page>
          }
        />
      </Route>
    </Routes>
  )
}
