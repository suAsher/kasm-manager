import { useQuery } from '@tanstack/react-query'
import { AlertTriangle } from 'lucide-react'

import { listNodeAlerts, type NodeAlert } from '../features/operations/api'

const REFETCH_INTERVAL_MS = 60_000

function describe(alert: NodeAlert): string {
  switch (alert.condition) {
    case 'DiskPressure':
      return '磁盘空间不足，节点正在驱逐 Pod'
    case 'MemoryPressure':
      return '内存紧张'
    case 'PIDPressure':
      return '进程数接近上限'
    case 'NetworkUnavailable':
      return '网络不可用'
    case 'Ready':
      return '节点未就绪'
    default:
      return alert.condition
  }
}

/**
 * NodeAlertBanner surfaces node-level trouble on every console screen.
 *
 * It sits in the shell rather than on a health page because the failure it is
 * here to catch — a node filling its disk and evicting desktops — cost a room of
 * annotators their sessions while the cluster had been reporting the condition
 * for hours. A signal nobody is looking at is not a signal.
 *
 * It renders nothing when the cluster is healthy, and nothing when the query
 * fails: a banner that cannot tell the difference between "no alerts" and "could
 * not ask" would train people to ignore it.
 */
export function NodeAlertBanner() {
  const alertsQuery = useQuery({
    queryFn: listNodeAlerts,
    queryKey: ['cluster', 'node-alerts'],
    refetchInterval: REFETCH_INTERVAL_MS,
    retry: false,
  })

  const alerts = alertsQuery.data ?? []
  if (alerts.length === 0) {
    return null
  }

  const critical = alerts.some((alert) => alert.severity === 'critical')

  return (
    <div
      className={critical ? 'node-alert node-alert--critical' : 'node-alert'}
      role="status"
    >
      <AlertTriangle aria-hidden="true" size={18} />
      <div className="node-alert-body">
        <strong>
          {critical ? '节点异常，可能导致桌面掉线' : '节点资源紧张'}
        </strong>
        <ul>
          {alerts.map((alert) => (
            <li key={`${alert.node}/${alert.condition}`}>
              <code>{alert.node}</code> — {describe(alert)}
              {alert.message ? <span className="muted"> （{alert.message}）</span> : null}
            </li>
          ))}
        </ul>
      </div>
    </div>
  )
}
