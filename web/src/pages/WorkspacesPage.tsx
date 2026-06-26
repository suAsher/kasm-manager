import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useSearchParams } from 'react-router-dom'

import { StatusBadge } from '../components/StatusBadge'
import {
  listWorkspaces,
  type WorkspaceAction,
  type WorkspaceFilters,
  type WorkspaceSummary,
  workspaceAction,
} from '../features/workspaces/api'

function filtersFromSearch(searchParams: URLSearchParams): WorkspaceFilters {
  return {
    accessType: searchParams.get('accessType') || undefined,
    gpu: searchParams.get('gpu') === 'true',
    image: searchParams.get('image') || undefined,
    namespace: searchParams.get('namespace') || undefined,
    phase: searchParams.get('phase') || undefined,
  }
}

export function WorkspacesPage() {
  const [searchParams, setSearchParams] = useSearchParams()
  const filters = filtersFromSearch(searchParams)
  const queryClient = useQueryClient()
  const query = useQuery({
    queryFn: () => listWorkspaces(filters),
    queryKey: ['workspaces', searchParams.toString()],
  })
  const actionMutation = useMutation({
    mutationFn: ({
      action,
      workspace,
    }: {
      action: WorkspaceAction
      workspace: WorkspaceSummary
    }) => workspaceAction(workspace.namespace, workspace.name, action),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ['workspaces'] }),
  })

  function updateFilter(key: keyof WorkspaceFilters, value: string | boolean) {
    const next = new URLSearchParams(searchParams)
    if (value === '' || value === false) {
      next.delete(key)
    } else {
      next.set(key, String(value))
    }
    setSearchParams(next, { replace: true })
  }

  return (
    <section className="page-stack">
      <div className="page-heading">
        <div>
          <p className="eyebrow">管理</p>
          <h1>工作区</h1>
          <p className="muted">查看、过滤和操作所有 Kasm 工作区。</p>
        </div>
        <Link className="primary-link" to="/workspaces/new">
          创建工作区
        </Link>
      </div>
      <div className="filter-bar">
        <label>
          命名空间
          <input
            onChange={(event) => updateFilter('namespace', event.target.value)}
            value={filters.namespace ?? ''}
          />
        </label>
        <label>
          阶段
          <select
            onChange={(event) => updateFilter('phase', event.target.value)}
            value={filters.phase ?? ''}
          >
            <option value="">全部</option>
            <option value="Running">Running</option>
            <option value="Stopped">Stopped</option>
            <option value="Pending">Pending</option>
            <option value="Degraded">Degraded</option>
            <option value="Failed">Failed</option>
          </select>
        </label>
        <label className="checkbox-label">
          <input
            checked={Boolean(filters.gpu)}
            onChange={(event) => updateFilter('gpu', event.target.checked)}
            type="checkbox"
          />
          仅 GPU
        </label>
      </div>
      <div className="table-panel">
        <table className="dense-table">
          <thead>
            <tr>
              <th>名称</th>
              <th>命名空间</th>
              <th>阶段</th>
              <th>镜像</th>
              <th>访问</th>
              <th>GPU</th>
              <th>节点</th>
              <th>重启</th>
              <th>操作</th>
            </tr>
          </thead>
          <tbody>
            {(query.data ?? []).map((workspace) => (
              <tr key={`${workspace.namespace}/${workspace.name}`}>
                <td>
                  <Link to={`/workspaces/${workspace.namespace}/${workspace.name}`}>
                    {workspace.name}
                  </Link>
                </td>
                <td>{workspace.namespace}</td>
                <td>
                  <StatusBadge phase={workspace.phase} />
                </td>
                <td>{workspace.image}</td>
                <td>{workspace.url || workspace.nodePort || '—'}</td>
                <td>{workspace.gpu?.count ? `GPU ${workspace.gpu.count}` : '—'}</td>
                <td>{workspace.nodeName || '—'}</td>
                <td>{workspace.restartCount ?? 0} 次</td>
                <td>
                  <WorkspaceRowActions
                    isBusy={actionMutation.isPending}
                    onAction={(action) => actionMutation.mutate({ action, workspace })}
                    workspace={workspace}
                  />
                </td>
              </tr>
            ))}
          </tbody>
        </table>
        {query.isLoading ? <p className="table-note">加载中…</p> : null}
        {!query.isLoading && (query.data?.length ?? 0) === 0 ? (
          <p className="table-note">暂无工作区</p>
        ) : null}
      </div>
    </section>
  )
}

function WorkspaceRowActions({
  isBusy,
  onAction,
  workspace,
}: {
  isBusy: boolean
  onAction: (action: WorkspaceAction) => void
  workspace: WorkspaceSummary
}) {
  if (workspace.phase === 'Stopped') {
    return (
      <button disabled={isBusy} onClick={() => onAction('start')} type="button">
        启动
      </button>
    )
  }
  return (
    <button disabled={isBusy} onClick={() => onAction('stop')} type="button">
      停止
    </button>
  )
}
