import { useQuery } from '@tanstack/react-query'

import { listWorkspaces } from '../features/workspaces/api'

export function DashboardPage() {
  const workspaces = useQuery({
    queryFn: () => listWorkspaces({}),
    queryKey: ['workspaces', 'dashboard'],
  })
  const items = workspaces.data ?? []
  const running = items.filter((item) => item.phase === 'Running').length
  const stopped = items.filter((item) => item.phase === 'Stopped').length
  const degraded = items.filter((item) => item.phase === 'Degraded').length
  const failed = items.filter((item) => item.phase === 'Failed').length
  const gpu = items.reduce((total, item) => total + (item.gpu?.count ?? 0), 0)

  return (
    <section className="page-stack">
      <div>
        <p className="eyebrow">Kasm Manager</p>
        <h1>集群概览</h1>
        <p className="muted">
          查看整个集群的 Kasm 工作区、资源容量、存储和发现任务。
        </p>
      </div>
      <div className="metric-grid">
        <article className="metric-card">
          <span>总工作区</span>
          <strong>{items.length}</strong>
          <small>Running {running} / Stopped {stopped}</small>
        </article>
        <article className="metric-card">
          <span>异常状态</span>
          <strong>{degraded + failed}</strong>
          <small>Degraded {degraded} / Failed {failed}</small>
        </article>
        <article className="metric-card">
          <span>请求 GPU</span>
          <strong>{gpu}</strong>
          <small>来自工作区规格汇总</small>
        </article>
      </div>
    </section>
  )
}
