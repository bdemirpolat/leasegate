import type { RequestStatus } from '../../api/requests'
import { Badge } from '../../components/Badge'

const labels: Record<RequestStatus, string> = {
  pending: 'Waiting for approval',
  approved: 'Approved',
  active: 'Active',
  expired: 'Expired',
  revoked: 'Revoked',
  rejected: 'Rejected',
  cancelled: 'Cancelled',
  done: 'Done',
}

const open: RequestStatus[] = ['pending', 'approved', 'active']

export function StatusBadge({ status }: { status: RequestStatus }) {
  return <Badge muted={!open.includes(status)}>{labels[status]}</Badge>
}
