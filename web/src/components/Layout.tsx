import { Link, NavLink, Outlet } from 'react-router'
import { useLogout, type Me } from '../api/auth'
import { useNotifications } from '../api/notifications'
import { Alert } from './Alert'
import { Button } from './Button'
import styles from './Layout.module.css'

type Props = {
  me: Me
  /** True for admins and for managers of a database. */
  manages: boolean
}

/** The header with the navigation, and the current page below it. */
export function Layout({ me, manages }: Props) {
  const logout = useLogout()
  const notifications = useNotifications()
  const unread = notifications.data?.filter((n) => !n.read).length ?? 0
  return (
    <>
      <header className={styles.header}>
        <div className={styles.row}>
          <Link to="/" className={styles.brand}>
            leasegate
          </Link>
          <div className={styles.account}>
            <NavLink to="/notifications" className={styles.link}>
              Notifications
              {unread > 0 && (
                <span className={styles.count}>
                  {unread}
                  <span className={styles.hidden}> unread</span>
                </span>
              )}
            </NavLink>
            <NavLink to="/profile" className={styles.link} title={me.email}>
              <span className={styles.name}>{me.name || me.email}</span>
            </NavLink>
            <Button
              variant="secondary"
              onClick={() => logout.mutate()}
              disabled={logout.isPending}
            >
              Log out
            </Button>
          </div>
        </div>
        <nav className={styles.nav} aria-label="Main">
          <Item to="/">Requests</Item>
          {manages && <Item to="/databases">Databases</Item>}
          {manages && <Item to="/policies">Policies</Item>}
          {me.is_admin && (
            <>
              <Item to="/groups">Groups</Item>
              <Item to="/users">Users</Item>
              <Item to="/identity-providers">Identity providers</Item>
              <Item to="/settings">Settings</Item>
            </>
          )}
          {me.can_see_history && (
            <>
              <Item to="/activity">Activity</Item>
              <Item to="/history">History</Item>
            </>
          )}
          {manages && <Item to="/audit">Audit log</Item>}
        </nav>
      </header>
      {logout.error && <Alert>{logout.error.message}</Alert>}
      {/* A new time zone draws the page again. */}
      <Outlet key={me.time_zone} />
    </>
  )
}

function Item({ to, children }: { to: string; children: string }) {
  return (
    <NavLink to={to} end={to === '/'} className={styles.link}>
      {children}
    </NavLink>
  )
}
