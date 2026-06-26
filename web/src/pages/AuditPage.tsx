import { useQuery } from '@tanstack/react-query'

import { listAuditEvents, type AuditEvent } from '../features/operations/api'

export function AuditPage() {
  const query = useQuery({ queryFn: () => listAuditEvents(50), queryKey: ['ops', 'audit'] })

  if (query.isLoading) {
    return <div className="empty-state" role="status">正在加载审计日志…</div>
  }

  return (
    <section className="page-stack">
      <div>
        <p className="eyebrow">集群操作</p>
        <h1>审计日志</h1>
        <p className="muted">展示管理员操作，不渲染敏感摘要字段。</p>
      </div>
      <div className="table-panel">
        <table className="dense-table">
          <thead>
            <tr>
              <th>时间</th>
              <th>动作</th>
              <th>对象</th>
              <th>结果</th>
              <th>请求</th>
              <th>摘要</th>
            </tr>
          </thead>
          <tbody>
            {(query.data ?? []).map((event) => (
              <tr key={event.metadata.name}>
                <td>{event.spec.timestamp ?? '—'}</td>
                <td>{event.spec.action}</td>
                <td>{objectLabel(event)}</td>
                <td>{event.spec.result}</td>
                <td>{event.spec.requestID ?? '—'}</td>
                <td>{safeSummary(event).join(', ') || '—'}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </section>
  )
}

function objectLabel(event: AuditEvent) {
  const object = event.spec.object
  if (!object) {
    return '—'
  }
  return `${object.kind ?? 'Object'} ${object.namespace ? `${object.namespace}/` : ''}${
    object.name ?? ''
  }`
}

function safeSummary(event: AuditEvent) {
  return Object.entries(event.spec.summary ?? {})
    .filter(([key, value]) => !sensitiveName(key) && value !== '[REDACTED]')
    .map(([key, value]) => `${key}=${value}`)
}

function sensitiveName(name: string) {
  return /(pass|password|token|secret|api_key|vnc_pw)/i.test(name)
}
