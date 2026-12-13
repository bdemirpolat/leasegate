import { Link } from 'react-router'
import { useNotifications, useReadNotifications } from '../../api/notifications'
import { Alert } from '../../components/Alert'
import { Badge } from '../../components/Badge'
import { Button } from '../../components/Button'
import { Loaded } from '../../components/Loaded'
import { Page } from '../../components/Page'
import { Table } from '../../components/Table'
import { TimeAgo } from '../../components/Time'

/** Opening a notification marks it as read. */
export function NotificationsPage() {
  const notifications = useNotifications()
  const read = useReadNotifications()
  return (
    <Page
      title="Notifications"
      actions={
        notifications.data?.some((n) => !n.read) && (
          <Button
            variant="secondary"
            disabled={read.isPending}
            onClick={() => read.mutate(undefined)}
          >
            Mark all as read
          </Button>
        )
      }
    >
      {read.error && <Alert>{read.error.message}</Alert>}
      <Loaded query={notifications} empty="You have no notifications.">
        {(list) => (
          <Table columns={['Message', 'Time']}>
            {list.map((n) => (
              <tr key={n.id}>
                <td>
                  <Link
                    to={n.request_id ? `/requests/${n.request_id}` : '/profile'}
                    onClick={() => !n.read && read.mutate(n.id)}
                  >
                    {n.text}
                  </Link>
                  {!n.read && <Badge>New</Badge>}
                </td>
                <td>
                  <TimeAgo iso={n.created_at} />
                </td>
              </tr>
            ))}
          </Table>
        )}
      </Loaded>
    </Page>
  )
}
