import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Link, useSearchParams } from 'react-router-dom'

import { ConfirmDialog } from '../components/ConfirmDialog'
import { CopyButton } from '../components/CopyButton'
import { StatusBadge } from '../components/StatusBadge'
import {
  deleteWorkspace,
  getWorkspaceCredentials,
  listWorkspaces,
  type WorkspaceAction,
  type WorkspaceFilters,
  type WorkspaceSummary,
  workspaceAction,
} from '../features/workspaces/api'
import { copyToClipboard } from '../utils/clipboard'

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
  const [deleteTarget, setDeleteTarget] = useState<WorkspaceSummary | null>(null)
  const [bulkDeleteOpen, setBulkDeleteOpen] = useState(false)
  const [selectedKeys, setSelectedKeys] = useState<ReadonlySet<string>>(new Set())
  const [bulkCopyBusy, setBulkCopyBusy] = useState(false)
  const [bulkMessage, setBulkMessage] = useState('')
  const filters = filtersFromSearch(searchParams)
  const queryClient = useQueryClient()
  const query = useQuery({
    queryFn: () => listWorkspaces(filters),
    queryKey: ['workspaces', searchParams.toString()],
  })
  const workspaces = query.data ?? []
  const selectedWorkspaces = workspaces.filter((workspace) =>
    selectedKeys.has(workspaceKey(workspace)),
  )
  const selectedCount = selectedWorkspaces.length
  const allVisibleSelected =
    workspaces.length > 0 && workspaces.every((workspace) => selectedKeys.has(workspaceKey(workspace)))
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
  const deleteMutation = useMutation({
    mutationFn: (workspace: WorkspaceSummary) => deleteWorkspace(workspace.namespace, workspace.name),
    onSuccess: () => {
      setDeleteTarget(null)
      void queryClient.invalidateQueries({ queryKey: ['workspaces'] })
    },
  })
  const bulkActionMutation = useMutation({
    mutationFn: ({
      action,
      workspaces,
    }: {
      action: WorkspaceAction
      workspaces: WorkspaceSummary[]
    }) =>
      Promise.all(
        workspaces.map((workspace) => workspaceAction(workspace.namespace, workspace.name, action)),
      ),
    onSuccess: () => {
      setBulkMessage('批量操作已提交')
      void queryClient.invalidateQueries({ queryKey: ['workspaces'] })
    },
  })
  const bulkDeleteMutation = useMutation({
    mutationFn: (workspaces: WorkspaceSummary[]) =>
      Promise.all(
        workspaces.map((workspace) => deleteWorkspace(workspace.namespace, workspace.name)),
      ),
    onSuccess: (_, deletedWorkspaces) => {
      setBulkDeleteOpen(false)
      setSelectedKeys((previous) => {
        const next = new Set(previous)
        for (const workspace of deletedWorkspaces) {
          next.delete(workspaceKey(workspace))
        }
        return next
      })
      setBulkMessage('批量删除已提交，PVC 会保留')
      void queryClient.invalidateQueries({ queryKey: ['workspaces'] })
    },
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

  function toggleWorkspace(workspace: WorkspaceSummary, selected: boolean) {
    setBulkMessage('')
    setSelectedKeys((previous) => {
      const next = new Set(previous)
      const key = workspaceKey(workspace)
      if (selected) {
        next.add(key)
      } else {
        next.delete(key)
      }
      return next
    })
  }

  function toggleAllVisible(selected: boolean) {
    setBulkMessage('')
    setSelectedKeys((previous) => {
      const next = new Set(previous)
      for (const workspace of workspaces) {
        const key = workspaceKey(workspace)
        if (selected) {
          next.add(key)
        } else {
          next.delete(key)
        }
      }
      return next
    })
  }

  function runBulkAction(action: WorkspaceAction) {
    if (selectedWorkspaces.length === 0) {
      return
    }
    setBulkMessage('')
    bulkActionMutation.mutate({ action, workspaces: selectedWorkspaces })
  }

  async function copySelectedCredentials() {
    if (selectedWorkspaces.length === 0) {
      return
    }
    setBulkCopyBusy(true)
    setBulkMessage('')
    try {
      const rows = await Promise.all(
        selectedWorkspaces.map(async (workspace) => ({
          credentials: await getWorkspaceCredentials(workspace.namespace, workspace.name),
          workspace,
        })),
      )
      await copyToClipboard(formatCredentialExport(rows))
      setBulkMessage(`已复制 ${rows.length} 个工作区的访问地址和账号密码`)
    } catch {
      setBulkMessage('复制失败，请重试')
    } finally {
      setBulkCopyBusy(false)
    }
  }

  const bulkBusy =
    bulkActionMutation.isPending ||
    bulkDeleteMutation.isPending ||
    bulkCopyBusy ||
    actionMutation.isPending ||
    deleteMutation.isPending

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
      {selectedCount > 0 ? (
        <div className="bulk-toolbar" role="region" aria-label="批量操作">
          <strong>已选择 {selectedCount} 个工作区</strong>
          <div className="inline-actions">
            <button disabled={bulkBusy} onClick={() => runBulkAction('start')} type="button">
              启动所选
            </button>
            <button disabled={bulkBusy} onClick={() => runBulkAction('stop')} type="button">
              停止所选
            </button>
            <button disabled={bulkBusy} onClick={() => runBulkAction('restart')} type="button">
              重启所选
            </button>
            <button disabled={bulkBusy} onClick={() => runBulkAction('rebuild')} type="button">
              重建所选
            </button>
            <button disabled={bulkBusy} onClick={() => void copySelectedCredentials()} type="button">
              复制访问与凭据
            </button>
            <button
              className="danger-outline"
              disabled={bulkBusy}
              onClick={() => setBulkDeleteOpen(true)}
              type="button"
            >
              删除所选
            </button>
          </div>
          {bulkMessage ? <span className="muted">{bulkMessage}</span> : null}
        </div>
      ) : null}
      <div className="table-panel">
        <table className="dense-table">
          <thead>
            <tr>
              <th className="select-cell">
                <input
                  aria-label="选择全部工作区"
                  checked={allVisibleSelected}
                  onChange={(event) => toggleAllVisible(event.target.checked)}
                  type="checkbox"
                />
              </th>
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
            {workspaces.map((workspace) => (
              <tr
                className={selectedKeys.has(workspaceKey(workspace)) ? 'selected-row' : undefined}
                key={`${workspace.namespace}/${workspace.name}`}
              >
                <td className="select-cell">
                  <input
                    aria-label={`选择 ${workspace.namespace}/${workspace.name}`}
                    checked={selectedKeys.has(workspaceKey(workspace))}
                    onChange={(event) => toggleWorkspace(workspace, event.target.checked)}
                    type="checkbox"
                  />
                </td>
                <td>
                  <Link to={`/workspaces/${workspace.namespace}/${workspace.name}`}>
                    {workspace.name}
                  </Link>
                </td>
                <td>{workspace.namespace}</td>
                <td>
                  <StatusBadge phase={workspace.phase} />
                </td>
                <td className="long-cell">
                  <CopyableValue
                    copyLabel={`复制镜像 ${workspace.name}`}
                    value={workspace.image}
                  />
                </td>
                <td className="long-cell">
                  <CopyableValue
                    copyLabel={`复制访问 ${workspace.name}`}
                    value={accessValue(workspace)}
                  />
                </td>
                <td>{workspace.gpu?.count ? `GPU ${workspace.gpu.count}` : '—'}</td>
                <td>{workspace.nodeName || '—'}</td>
                <td>{workspace.restartCount ?? 0} 次</td>
                <td>
                  <WorkspaceRowActions
                    isBusy={actionMutation.isPending || deleteMutation.isPending}
                    onAction={(action) => actionMutation.mutate({ action, workspace })}
                    onDelete={() => setDeleteTarget(workspace)}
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
      {deleteTarget ? (
        <ConfirmDialog
          confirmLabel="删除"
          description={
            <span>
              将删除工作区 <strong>{deleteTarget.namespace}/{deleteTarget.name}</strong> 和运行负载。
              <strong>PVC 会保留</strong>，需要时可在“持久化卷”页面单独删除。
            </span>
          }
          isBusy={deleteMutation.isPending}
          onCancel={() => setDeleteTarget(null)}
          onConfirm={() => deleteMutation.mutate(deleteTarget)}
          title="确认删除工作区"
        />
      ) : null}
      {bulkDeleteOpen ? (
        <ConfirmDialog
          confirmLabel="删除"
          description={
            <span>
              将删除所选 <strong>{selectedCount}</strong> 个工作区和运行负载。
              <strong>PVC 会保留</strong>，需要时可在“持久化卷”页面单独删除。
            </span>
          }
          isBusy={bulkDeleteMutation.isPending}
          onCancel={() => setBulkDeleteOpen(false)}
          onConfirm={() => bulkDeleteMutation.mutate(selectedWorkspaces)}
          title="确认删除所选工作区"
        />
      ) : null}
    </section>
  )
}

function workspaceKey(workspace: WorkspaceSummary) {
  return `${workspace.namespace}/${workspace.name}`
}

function accessValue(workspace: WorkspaceSummary) {
  return workspace.url || (workspace.nodePort ? String(workspace.nodePort) : '')
}

function formatCredentialExport(
  rows: Array<{
    credentials: { password: string; username: string }
    workspace: WorkspaceSummary
  }>,
) {
  return rows
    .map(({ credentials, workspace }) =>
      [
        `${workspace.namespace}/${workspace.name}`,
        `URL: ${accessValue(workspace) || '—'}`,
        `用户名: ${credentials.username}`,
        `密码: ${credentials.password}`,
      ].join('\n'),
    )
    .join('\n\n')
}

function CopyableValue({ copyLabel, value }: { copyLabel: string; value?: string }) {
  if (!value) {
    return <>—</>
  }
  return (
    <span className="copyable-value">
      <span title={value}>{value}</span>
      <CopyButton label={copyLabel} value={value} />
    </span>
  )
}

function WorkspaceRowActions({
  isBusy,
  onAction,
  onDelete,
  workspace,
}: {
  isBusy: boolean
  onAction: (action: WorkspaceAction) => void
  onDelete: () => void
  workspace: WorkspaceSummary
}) {
  const lifecycleAction = workspace.phase === 'Stopped' ? 'start' : 'stop'
  const lifecycleLabel = workspace.phase === 'Stopped' ? '启动' : '停止'
  return (
    <span className="inline-actions">
      <button disabled={isBusy} onClick={() => onAction(lifecycleAction)} type="button">
        {lifecycleLabel}
      </button>
      <button className="danger-outline" disabled={isBusy} onClick={onDelete} type="button">
        删除
      </button>
    </span>
  )
}
