import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Link, useSearchParams } from 'react-router-dom'

import { ConfirmDialog } from '../components/ConfirmDialog'
import { CopyButton } from '../components/CopyButton'
import { StatusBadge } from '../components/StatusBadge'
import {
  type AccessLink,
  createAccessLink,
  createAccessLinks,
  createOperatorLink,
  deleteWorkspace,
  listNamespaces,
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

/**
 * How often the list re-reads desktop occupancy while everything is settled.
 *
 * Matched to the session lease heartbeat: polling faster cannot surface
 * anything newer, and polling much slower would leave a desktop looking free
 * for longer than it takes somebody to be turned away from it.
 */
const WORKSPACE_POLL_INTERVAL_MS = 10_000

/** Matches the server's default so the control opens on what it would issue anyway. */
const OPERATOR_LINK_DEFAULT_DAYS = 30

/** The server clamps at 90 days; offering more would only mint a shorter link than asked. */
const OPERATOR_LINK_DAY_CHOICES = [1, 7, 30, 90]

/**
 * How often to poll while a workspace is mid-transition.
 *
 * Stopping and starting take seconds, but the phase in the CR is only written
 * once the controller has acted. A single refetch fired the instant the button
 * is clicked reads the old phase, so without this the console looks like it
 * ignored the click.
 */
const WORKSPACE_TRANSITION_POLL_MS = 2_000

/** Narrows the list to desktops somebody is on, to the free ones, or to the
 * ones idle long enough to be worth stopping. */
type UsageFilter = 'all' | 'idle' | 'inuse' | 'stale'

/**
 * Hours of disuse after which a desktop is worth reclaiming.
 *
 * A running desktop costs about 2.4 GiB whether or not anybody is connected to
 * it, and a hundred of them fill three nodes. This is the line the console draws
 * for "nobody has touched this in a while" — it stops nothing by itself; the
 * decision stays with whoever is reading the list.
 */
const IDLE_THRESHOLD_HOURS = 4

/**
 * Hours a desktop has sat unused. Null means the question cannot be answered:
 * either somebody is on it, or nothing has been recorded for it yet.
 *
 * A missing mark reads as unknown rather than as "forever idle". The mark is
 * only written when a session ends, so every desktop starts without one — and
 * treating that as "nobody has ever used this" would invite stopping a desktop
 * somebody was working on an hour ago.
 */
function idleHours(workspace: WorkspaceSummary): number | null {
  if (workspace.session?.active || !workspace.lastSessionAt) {
    return null
  }
  const since = Date.parse(workspace.lastSessionAt)
  if (Number.isNaN(since)) {
    return null
  }
  return Math.max(0, (Date.now() - since) / 3_600_000)
}

function isStale(workspace: WorkspaceSummary): boolean {
  const hours = idleHours(workspace)
  return hours !== null && hours >= IDLE_THRESHOLD_HOURS
}

function describeIdle(workspace: WorkspaceSummary): string {
  const hours = idleHours(workspace)
  if (hours === null) {
    return workspace.session?.active ? '' : '未记录'
  }
  if (hours < 1) {
    return '刚空闲'
  }
  if (hours < 24) {
    return `闲置 ${Math.floor(hours)} 小时`
  }
  return `闲置 ${Math.floor(hours / 24)} 天`
}

/**
 * The namespaces offered by the filter.
 *
 * Keeps whatever is already selected even when the cluster listing does not
 * include it — a bookmarked URL naming a namespace that has since been removed
 * should show an empty list under that name, not silently switch to showing
 * everything.
 */
function namespaceChoices(available: string[] | undefined, selected?: string): string[] {
  const names = [...(available ?? [])].sort()
  if (selected && !names.includes(selected)) {
    return [selected, ...names]
  }
  return names
}

/** Phases that settle on their own and need no accelerated polling. */
const SETTLED_PHASES: ReadonlySet<string> = new Set(['Failed', 'Running', 'Stopped'])

function isSettled(workspaces: WorkspaceSummary[] | undefined): boolean {
  if (!workspaces || workspaces.length === 0) {
    return true
  }
  return workspaces.every((workspace) => SETTLED_PHASES.has(workspace.phase ?? ''))
}

export function WorkspacesPage() {
  const [searchParams, setSearchParams] = useSearchParams()
  const [deleteTarget, setDeleteTarget] = useState<WorkspaceSummary | null>(null)
  const [bulkDeleteOpen, setBulkDeleteOpen] = useState(false)
  const [selectedKeys, setSelectedKeys] = useState<ReadonlySet<string>>(new Set())
  const [bulkCopyBusy, setBulkCopyBusy] = useState(false)
  const [bulkMessage, setBulkMessage] = useState('')
  const [operatorLinkDays, setOperatorLinkDays] = useState(OPERATOR_LINK_DEFAULT_DAYS)
  const [usageFilter, setUsageFilter] = useState<UsageFilter>('all')
  const filters = filtersFromSearch(searchParams)
  const queryClient = useQueryClient()
  const query = useQuery({
    queryFn: () => listWorkspaces(filters),
    queryKey: ['workspaces', searchParams.toString()],
    // Occupancy changes without anyone touching this page: somebody connects to
    // a desktop or walks away from one. A list that only updates on a manual
    // reload shows a stale picture of who is on what, which is exactly the
    // question this page exists to answer.
    refetchInterval: (query) =>
      isSettled(query.state.data) ? WORKSPACE_POLL_INTERVAL_MS : WORKSPACE_TRANSITION_POLL_MS,
    // Keep polling when the tab is in the background so the view is current the
    // moment it is looked at again, rather than one interval behind.
    refetchIntervalInBackground: false,
    // Show the previous rows while a refetch is in flight; without this the
    // table blanks on every poll.
    placeholderData: (previous) => previous,
  })
  // The namespaces come from the cluster rather than from the rows on screen:
  // filtering to a namespace whose desktops are all stopped has to stay
  // possible, and that namespace appears in no row.
  const namespacesQuery = useQuery({
    queryFn: listNamespaces,
    queryKey: ['namespaces'],
    retry: false,
    staleTime: 60_000,
  })
  const namespaceOptions = namespaceChoices(
    namespacesQuery.data?.map((namespace) => namespace.name),
    filters.namespace,
  )
  const allWorkspaces = query.data ?? []
  const inUseCount = allWorkspaces.filter((workspace) => workspace.session?.active).length
  // Occupancy is not part of the API's filter set — it comes from the session
  // leases the listing is annotated with — so it is narrowed here rather than
  // being pushed into the query.
  const staleCount = allWorkspaces.filter(isStale).length
  const workspaces = allWorkspaces.filter((workspace) => {
    if (usageFilter === 'all') {
      return true
    }
    if (usageFilter === 'stale') {
      return isStale(workspace)
    }
    const inUse = Boolean(workspace.session?.active)
    return usageFilter === 'inuse' ? inUse : !inUse
  })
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
      const [rows, links] = await Promise.all([
        Promise.all(
          selectedWorkspaces.map(async (workspace) => ({
            credentials: await getWorkspaceCredentials(workspace.namespace, workspace.name),
            workspace,
          })),
        ),
        // The signed link is the only address an end user can actually open, so
        // it ships alongside the credentials rather than leaving the operator to
        // hand out the desktop URL, which always answers "link expired".
        createAccessLinks(
          selectedWorkspaces.map(({ name, namespace }) => ({ name, namespace })),
        ),
      ])
      const copied = await copyToClipboard(formatCredentialExport(rows, links))
      setBulkMessage(
        copied
          ? `已复制 ${rows.length} 个工作区的访问链接、桌面地址和账号密码`
          : '浏览器阻止了自动复制，请改用单行的「复制访问链接」，或在受信任的域名下打开控制台',
      )
    } catch {
      setBulkMessage('复制失败，请重试')
    } finally {
      setBulkCopyBusy(false)
    }
  }

  /**
   * Mints a management link for the namespace currently being viewed.
   *
   * A management link is namespace-scoped, so it needs one to be chosen: issuing
   * "whatever namespace the first row happened to be in" would hand out
   * authority over desktops the operator was not looking at.
   */
  async function issueOperatorLink() {
    const namespace = filters.namespace
    if (!namespace) {
      setBulkMessage('请先在上方筛选一个命名空间，管理链接是按命名空间签发的')
      return
    }
    setBulkCopyBusy(true)
    setBulkMessage('')
    try {
      const link = await createOperatorLink(namespace, operatorLinkDays * 24)
      const expires = new Date(link.expiresAt).toLocaleDateString()
      setBulkMessage(
        (await copyToClipboard(link.url))
          ? `已复制 ${namespace} 的管理链接，有效期至 ${expires}`
          : `浏览器阻止了自动复制。管理链接（有效期至 ${expires}）：${link.url}`,
      )
    } catch {
      setBulkMessage('签发管理链接失败，请重试')
    } finally {
      setBulkCopyBusy(false)
    }
  }

  async function copySelectedAccessLinks() {
    if (selectedWorkspaces.length === 0) {
      return
    }
    setBulkCopyBusy(true)
    setBulkMessage('')
    try {
      const links = await createAccessLinks(
        selectedWorkspaces.map(({ name, namespace }) => ({ name, namespace })),
      )
      const copied = await copyToClipboard(formatAccessLinkExport(links))
      setBulkMessage(
        copied
          ? `已复制 ${links.length} 条访问链接（CSV）`
          : '浏览器阻止了自动复制，请改用单行的「复制访问链接」，或在受信任的域名下打开控制台',
      )
    } catch {
      setBulkMessage('生成访问链接失败，请重试')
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
          <select
            onChange={(event) => updateFilter('namespace', event.target.value)}
            value={filters.namespace ?? ''}
          >
            <option value="">全部</option>
            {namespaceOptions.map((name) => (
              <option key={name} value={name}>
                {name}
              </option>
            ))}
          </select>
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
        <label>
          使用状态
          <select
            onChange={(event) => setUsageFilter(event.target.value as UsageFilter)}
            value={usageFilter}
          >
            <option value="all">全部</option>
            <option value="inuse">仅使用中</option>
            <option value="idle">仅空闲</option>
            <option value="stale">{`仅闲置 ≥${IDLE_THRESHOLD_HOURS} 小时`}</option>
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
        <span className="muted">
          {`共 ${allWorkspaces.length} 台 · 使用中 ${inUseCount} · 空闲 ${
            allWorkspaces.length - inUseCount
          } · 闲置 ≥${IDLE_THRESHOLD_HOURS} 小时 ${staleCount}`}
        </span>
      </div>
      {bulkMessage ? (
        <p className="muted" role="status">
          {bulkMessage}
        </p>
      ) : null}
      <div className="bulk-toolbar" role="region" aria-label="管理链接">
        <strong>管理链接</strong>
        <span className="muted">
          发给桌面管理人：可查看占用情况并重启，但看不到访问链接和密码
        </span>
        <div className="inline-actions">
          <label>
            有效期
            <select
              onChange={(event) => setOperatorLinkDays(Number(event.target.value))}
              value={operatorLinkDays}
            >
              {OPERATOR_LINK_DAY_CHOICES.map((days) => (
                <option key={days} value={days}>
                  {days} 天
                </option>
              ))}
            </select>
          </label>
          <button disabled={bulkCopyBusy} onClick={() => void issueOperatorLink()} type="button">
            签发并复制管理链接
          </button>
        </div>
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
            <button disabled={bulkBusy} onClick={() => void copySelectedAccessLinks()} type="button">
              复制访问链接（发给用户）
            </button>
            <button disabled={bulkBusy} onClick={() => void copySelectedCredentials()} type="button">
              复制链接+凭据（管理用）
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
              <th>使用状态</th>
              <th>链接有效期</th>
              <th>访问链接</th>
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
                <td>
                  <SessionBadge workspace={workspace} />
                </td>
                <td>
                  <AccessLinkStatus expiresAt={workspace.accessLinkExpiresAt} />
                </td>
                <td>
                  <CopyAccessLinkButton
                    onCopied={setBulkMessage}
                    workspace={workspace}
                  />
                </td>
                <td>{describeGPU(workspace.gpu)}</td>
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

/** Shared slices carry no device count, so reading count alone hides them. */
/**
 * Shows whether somebody is on the desktop right now.
 *
 * Occupancy is reported by the portal proxy, which every desktop stream passes
 * through, so it reflects live connections rather than whether the pod happens
 * to be running.
 */
function SessionBadge({ workspace }: { workspace: WorkspaceSummary }) {
  const session = workspace.session
  if (!session?.active) {
    // The duration matters more than the state: "idle" describes 96 of these
    // desktops, and which of them to stop turns entirely on how long.
    return (
      <span
        className={
          isStale(workspace) ? 'session-badge session-badge--stale' : 'session-badge session-badge--idle'
        }
      >
        {describeIdle(workspace) || '空闲'}
      </span>
    )
  }
  return (
    <span className="session-badge session-badge--active" title={describeSessionStart(session)}>
      使用中
    </span>
  )
}

function describeSessionStart(session: NonNullable<WorkspaceSummary['session']>) {
  if (!session.startedAt) {
    return '使用中'
  }
  const minutes = Math.max(0, Math.round((Date.now() - Date.parse(session.startedAt)) / 60000))
  if (minutes < 1) {
    return '刚刚接入'
  }
  if (minutes < 60) {
    return `已连接 ${minutes} 分钟`
  }
  return `已连接 ${Math.floor(minutes / 60)} 小时 ${minutes % 60} 分钟`
}

/**
 * Reports whether an outstanding access link is still usable.
 *
 * Links are stateless signed tokens, so this reflects the last link issued from
 * the console; one minted elsewhere is invisible here. Links also slide while a
 * desktop is in use, so an "expiring" label is a floor, not a deadline.
 */
function AccessLinkStatus({ expiresAt }: { expiresAt?: string }) {
  if (!expiresAt) {
    return <span className="session-badge session-badge--idle">未签发</span>
  }
  const remainingMs = Date.parse(expiresAt) - Date.now()
  if (Number.isNaN(remainingMs) || remainingMs <= 0) {
    return <span className="session-badge session-badge--expired">已过期</span>
  }
  if (remainingMs < 86400000) {
    const hours = Math.max(1, Math.round(remainingMs / 3600000))
    return <span className="session-badge session-badge--expiring">剩 {hours} 小时</span>
  }
  // Rounded, not floored: a freshly issued 30-day link should read "剩 30 天"
  // rather than "剩 29 天" because a few milliseconds have already elapsed.
  const days = Math.round(remainingMs / 86400000)
  return <span className="session-badge session-badge--valid">剩 {days} 天</span>
}

function describeGPU(gpu: WorkspaceSummary['gpu']) {
  if (!gpu) {
    return '—'
  }
  if (gpu.mode === 'Shared') {
    const cores = gpu.cores ? `${gpu.cores}%` : '默认'
    const memory = gpu.memoryMiB ? `${gpu.memoryMiB}MiB` : '默认'
    return `共享 ${cores} / ${memory}`
  }
  if (gpu.count) {
    return `独占 ${gpu.count}`
  }
  return '—'
}

function accessValue(workspace: WorkspaceSummary) {
  return workspace.url || (workspace.nodePort ? String(workspace.nodePort) : '')
}

/** CSV so a hundred links can be pasted straight into a spreadsheet. */
function formatAccessLinkExport(links: AccessLink[]) {
  const header = '命名空间,工作区,访问链接,有效期至'
  const rows = links.map((link) =>
    [link.namespace, link.name, link.url, new Date(link.expiresAt).toLocaleString()]
      .map((field) => `"${String(field).replace(/"/gu, '""')}"`)
      .join(','),
  )
  return [header, ...rows].join('\n')
}

function formatCredentialExport(
  rows: Array<{
    credentials: { password: string; username: string }
    workspace: WorkspaceSummary
  }>,
  links: AccessLink[] = [],
) {
  const linkByKey = new Map(links.map((link) => [`${link.namespace}/${link.name}`, link.url]))
  return rows
    .map(({ credentials, workspace }) => {
      const key = `${workspace.namespace}/${workspace.name}`
      return [
        key,
        `发给用户的访问链接: ${linkByKey.get(key) ?? '—'}`,
        `桌面地址(仅管理员可开，勿发给用户): ${accessValue(workspace) || '—'}`,
        `VNC 用户名: ${credentials.username}`,
        `VNC 密码: ${credentials.password}`,
      ].join('\n')
    })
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

/**
 * Copies a freshly signed link for one desktop.
 *
 * This replaced a column that showed the workspace's raw /desktop/ URL. That
 * address only opens for someone who already holds a grant or an administrator
 * session, so every time it was copied and forwarded the recipient was told
 * their access had expired — when in fact they had never been given a usable
 * link at all. The console must not offer an address that cannot be handed on.
 */
function CopyAccessLinkButton({
  onCopied,
  workspace,
}: {
  onCopied: (message: string) => void
  workspace: WorkspaceSummary
}) {
  const [busy, setBusy] = useState(false)
  // Held only when the copy silently failed, so the link can still be taken by
  // hand rather than being lost behind a button that reported success.
  const [fallbackLink, setFallbackLink] = useState('')

  async function copy() {
    setBusy(true)
    setFallbackLink('')
    try {
      const link = await createAccessLink(workspace.namespace, workspace.name)
      const expires = new Date(link.expiresAt).toLocaleDateString()
      if (await copyToClipboard(link.url)) {
        onCopied(`已复制 ${workspace.name} 的访问链接，有效期至 ${expires}，可直接发给用户`)
        return
      }
      setFallbackLink(link.url)
      onCopied(`浏览器阻止了自动复制，请手动复制 ${workspace.name} 的链接（有效期至 ${expires}）`)
    } catch {
      onCopied(`生成 ${workspace.name} 的访问链接失败，请重试`)
    } finally {
      setBusy(false)
    }
  }

  // A second click is a fresh user gesture, which is exactly what the legacy
  // copy path needs and what the first click could not provide: the link had to
  // be fetched first, and the gesture does not survive the await.
  function copyHeldLink() {
    void copyToClipboard(fallbackLink).then((copied) => {
      onCopied(
        copied
          ? `已复制 ${workspace.name} 的访问链接`
          : `仍无法自动复制，请手动选中下面的链接复制`,
      )
    })
  }

  return (
    <span className="inline-actions">
      <button disabled={busy} onClick={() => void copy()} type="button">
        {busy ? '生成中…' : '复制访问链接'}
      </button>
      {fallbackLink ? (
        <>
          <button onClick={copyHeldLink} type="button">
            点此复制
          </button>
          {/*
            Rendered as text rather than an input on purpose. Selecting a page
            with Ctrl+A does not pick up the value of an input element, so a
            link shown that way went missing from whatever the operator pasted.
          */}
          <code className="fallback-link">{fallbackLink}</code>
        </>
      ) : null}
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
