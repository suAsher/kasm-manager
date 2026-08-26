import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { useParams } from 'react-router-dom'

import { ConfirmDialog } from '../components/ConfirmDialog'
import { CopyButton } from '../components/CopyButton'
import { ResourceTable } from '../components/ResourceTable'
import { StatusBadge } from '../components/StatusBadge'
import { ApiError } from '../api/client'
import {
  type AccessLink,
  createAccessLink,
  deleteWorkspace,
  getWorkspace,
  getWorkspaceCredentials,
  getWorkspaceLogs,
  type WorkspaceAction,
  type WorkspaceCredentials,
  type WorkspaceDetail,
  workspaceAction,
} from '../features/workspaces/api'

type TabID = 'access' | 'audit' | 'configuration' | 'events' | 'logs' | 'overview' | 'pod' | 'pvc'

const tabs: Array<{ id: TabID; label: string }> = [
  { id: 'overview', label: '概览/条件' },
  { id: 'access', label: '访问与凭据' },
  { id: 'configuration', label: '配置' },
  { id: 'pod', label: 'Pod/节点' },
  { id: 'pvc', label: 'PVC' },
  { id: 'events', label: '事件' },
  { id: 'logs', label: '日志' },
  { id: 'audit', label: '审计' },
]

export function WorkspaceDetailPage() {
  const { name = '', namespace = '' } = useParams()
  const [activeTab, setActiveTab] = useState<TabID>('overview')
  const [credentials, setCredentials] = useState<WorkspaceCredentials | null>(null)
  const [confirm, setConfirm] = useState<'delete' | 'rebuild' | null>(null)
  const [error, setError] = useState('')
  const queryClient = useQueryClient()
  const detail = useQuery({
    enabled: Boolean(namespace && name),
    queryFn: () => getWorkspace(namespace, name),
    queryKey: ['workspace', namespace, name],
  })
  const logs = useQuery({
    enabled: activeTab === 'logs' && Boolean(namespace && name),
    queryFn: () => getWorkspaceLogs(namespace, name),
    queryKey: ['workspace-logs', namespace, name],
  })
  const actionMutation = useMutation({
    mutationFn: (action: WorkspaceAction) => workspaceAction(namespace, name, action),
    onError: (caught) => setError(errorMessage(caught)),
    onSuccess: (_result, action) => {
      if (action === 'reset-password') {
        setCredentials(null)
      }
      setConfirm(null)
      void queryClient.invalidateQueries({ queryKey: ['workspace', namespace, name] })
      void queryClient.invalidateQueries({ queryKey: ['workspaces'] })
    },
  })
  const deleteMutation = useMutation({
    mutationFn: () => deleteWorkspace(namespace, name),
    onError: (caught) => setError(errorMessage(caught)),
    onSuccess: () => {
      setConfirm(null)
      void queryClient.invalidateQueries({ queryKey: ['workspaces'] })
    },
  })

  useEffect(() => {
    setCredentials(null)
  }, [namespace, name])

  async function revealCredentials() {
    setError('')
    setCredentials(await getWorkspaceCredentials(namespace, name))
  }

  function resetCredentials() {
    setError('')
    actionMutation.mutate('reset-password')
  }

  if (detail.isLoading) {
    return <main role="status">加载工作区详情…</main>
  }
  if (!detail.data) {
    return <main className="empty-state">工作区不存在</main>
  }

  const workspace = detail.data.workspace
  const phase = workspace.status?.phase
  const isStopped = phase === 'Stopped'

  return (
    <section className="page-stack">
      <div className="page-heading">
        <div>
          <p className="eyebrow detail-eyebrow">
            {workspace.metadata.namespace} / {workspace.spec?.image?.repository}
          </p>
          <h1>{workspace.metadata.name}</h1>
          <p className="muted">
            <StatusBadge phase={phase} /> {workspace.status?.url || '暂无访问地址'}
          </p>
        </div>
        <div className="action-bar">
          <button
            disabled={actionMutation.isPending}
            onClick={() => actionMutation.mutate(isStopped ? 'start' : 'stop')}
            type="button"
          >
            {isStopped ? '启动' : '停止'}
          </button>
          <button
            disabled={actionMutation.isPending}
            onClick={() => actionMutation.mutate('restart')}
            type="button"
          >
            重启
          </button>
          <button onClick={() => setConfirm('rebuild')} type="button">
            重建
          </button>
          <button className="danger-outline" onClick={() => setConfirm('delete')} type="button">
            删除
          </button>
        </div>
      </div>
      {error ? <p className="form-error">{error}</p> : null}
      <div className="tabs" role="tablist">
        {tabs.map((tab) => (
          <button
            aria-selected={activeTab === tab.id}
            className={activeTab === tab.id ? 'tab active' : 'tab'}
            key={tab.id}
            onClick={() => setActiveTab(tab.id)}
            role="tab"
            type="button"
          >
            {tab.label}
          </button>
        ))}
      </div>
      <div className="detail-panel">
        {renderTab(
          activeTab,
          detail.data,
          credentials,
          revealCredentials,
          resetCredentials,
          actionMutation.isPending,
          logs.data?.logs,
        )}
      </div>
      {confirm === 'rebuild' ? (
        <ConfirmDialog
          description="将删除当前 Pod 并由控制器重新拉起，现有 PVC 不会删除。"
          isBusy={actionMutation.isPending}
          onCancel={() => setConfirm(null)}
          onConfirm={() => actionMutation.mutate('rebuild')}
          title="确认重建"
        />
      ) : null}
      {confirm === 'delete' ? (
        <ConfirmDialog
          description={
            <span>
              删除工作区对象和运行负载。<strong>PVC 将保留</strong>，可后续手动清理。
            </span>
          }
          isBusy={deleteMutation.isPending}
          onCancel={() => setConfirm(null)}
          onConfirm={() => deleteMutation.mutate()}
          title="确认删除"
        />
      ) : null}
    </section>
  )
}

function renderTab(
  tab: TabID,
  detail: WorkspaceDetail,
  credentials: WorkspaceCredentials | null,
  revealCredentials: () => Promise<void>,
  resetCredentials: () => void,
  resetCredentialsBusy: boolean,
  logs?: string,
) {
  switch (tab) {
    case 'overview':
      return <OverviewTab detail={detail} />
    case 'access':
      return (
        <AccessTab
          credentials={credentials}
          detail={detail}
          revealCredentials={revealCredentials}
          resetCredentials={resetCredentials}
          resetCredentialsBusy={resetCredentialsBusy}
        />
      )
    case 'configuration':
      return <ConfigurationTab detail={detail} />
    case 'pod':
      return <PodTab detail={detail} />
    case 'pvc':
      return <PVCTab detail={detail} />
    case 'events':
      return <EventsTab detail={detail} />
    case 'logs':
      return <pre className="log-view">{logs || '日志加载中…'}</pre>
    case 'audit':
      return <p className="muted">审计列表将在后续页面统一接入。</p>
  }
}

function OverviewTab({ detail }: { detail: WorkspaceDetail }) {
  const conditions = detail.workspace.status?.conditions ?? []
  return (
    <div className="split-panel">
      <ResourceTable
        rows={[
          { label: '阶段', value: <StatusBadge phase={detail.workspace.status?.phase} /> },
          { label: '访问地址', value: detail.workspace.status?.url },
          { label: 'Pod', value: detail.workspace.status?.podName },
          { label: '节点', value: detail.workspace.status?.nodeName },
          { label: '重启次数', value: `${detail.workspace.status?.restartCount ?? 0} 次` },
        ]}
      />
      <div>
        <h2>条件</h2>
        {conditions.map((condition) => (
          <p className="condition-line" key={condition.type}>
            <strong>{condition.type}</strong> {condition.status} {condition.reason}{' '}
            {condition.message}
          </p>
        ))}
      </div>
    </div>
  )
}

function AccessTab({
  credentials,
  detail,
  revealCredentials,
  resetCredentials,
  resetCredentialsBusy,
}: {
  credentials: WorkspaceCredentials | null
  detail: WorkspaceDetail
  revealCredentials: () => Promise<void>
  resetCredentials: () => void
  resetCredentialsBusy: boolean
}) {
  return (
    <div className="split-panel">
      <ResourceTable
        rows={[
          { label: '类型', value: detail.workspace.spec?.access?.type },
          { label: '端口', value: detail.workspace.spec?.access?.port },
          { label: 'NodePort', value: detail.workspace.spec?.access?.nodePort },
          {
            label: 'URL',
            value: (
              <CopyableDetailValue
                copyLabel="复制访问地址"
                value={detail.workspace.status?.url}
              />
            ),
          },
        ]}
      />
      <div className="credential-card">
        <h2>凭据</h2>
        <div className="credential-line">
          <span>用户名：{credentials?.username ?? 'kasm_user'}</span>
          <CopyButton label="复制用户名" value={credentials?.username ?? 'kasm_user'} />
        </div>
        <div className="credential-line">
          <span>
            密码：<span>{credentials?.password ?? '••••••••'}</span>
          </span>
          {credentials?.password ? (
            <CopyButton label="复制密码" value={credentials.password} />
          ) : null}
        </div>
        <div className="inline-actions">
          <button onClick={() => void revealCredentials()} type="button">
            显示凭据
          </button>
          <button disabled={resetCredentialsBusy} onClick={resetCredentials} type="button">
            重置密码
          </button>
        </div>
      </div>
      <AccessLinkCard
        name={detail.workspace.metadata.name}
        namespace={detail.workspace.metadata.namespace}
      />
    </div>
  )
}

/**
 * Issues the signed link an end user opens. The link carries its own
 * authorisation, so recipients never need a console account and never see the
 * workspace's VNC password.
 */
function AccessLinkCard({ name, namespace }: { name: string; namespace: string }) {
  const [link, setLink] = useState<AccessLink | null>(null)
  const [error, setError] = useState('')
  const mutation = useMutation({
    mutationFn: () => createAccessLink(namespace, name),
    onError: (caught) => setError(errorMessage(caught)),
    onSuccess: (issued) => {
      setError('')
      setLink(issued)
    },
  })

  return (
    <div className="credential-card">
      <h2>访问链接</h2>
      <p className="muted">发给使用者的一次性登录链接，过期后重新生成即可。</p>
      {link ? (
        <>
          <div className="credential-line">
            <span className="copyable-value" title={link.url}>
              {link.url}
            </span>
            <CopyButton label="复制访问链接" value={link.url} />
          </div>
          <p className="muted">有效期至 {new Date(link.expiresAt).toLocaleString()}</p>
        </>
      ) : null}
      {error ? <p role="alert">{error}</p> : null}
      <div className="inline-actions">
        <button disabled={mutation.isPending} onClick={() => mutation.mutate()} type="button">
          生成访问链接
        </button>
      </div>
    </div>
  )
}

function CopyableDetailValue({
  copyLabel,
  value,
}: {
  copyLabel: string
  value?: string | number
}) {
  if (!value) {
    return <>—</>
  }
  return (
    <span className="copyable-value">
      <span title={String(value)}>{value}</span>
      <CopyButton label={copyLabel} value={value} />
    </span>
  )
}

function ConfigurationTab({ detail }: { detail: WorkspaceDetail }) {
  const resources = detail.workspace.spec?.resources
  return (
    <ResourceTable
      rows={[
        {
          label: '镜像',
          value: (
            <CopyableDetailValue
              copyLabel="复制镜像"
              value={detail.workspace.spec?.image?.repository}
            />
          ),
        },
        { label: 'CPU', value: `${resources?.cpuRequest ?? '—'} / ${resources?.cpuLimit ?? '—'}` },
        {
          label: '内存',
          value: `${resources?.memoryRequest ?? '—'} / ${resources?.memoryLimit ?? '—'}`,
        },
        { label: 'GPU', value: resources?.gpu?.count ? `GPU ${resources.gpu.count}` : '—' },
      ]}
    />
  )
}

function PodTab({ detail }: { detail: WorkspaceDetail }) {
  return (
    <ResourceTable
      rows={[
        { label: 'Pod', value: detail.pod?.metadata?.name || detail.workspace.status?.podName },
        { label: '节点', value: detail.pod?.spec?.nodeName || detail.workspace.status?.nodeName },
        { label: '状态', value: detail.pod?.status?.phase },
      ]}
    />
  )
}

function PVCTab({ detail }: { detail: WorkspaceDetail }) {
  return (
    <ResourceTable
      rows={[
        { label: 'PVC', value: detail.pvc?.metadata?.name },
        { label: 'StorageClass', value: detail.pvc?.spec?.storageClassName },
        { label: '容量', value: detail.pvc?.spec?.resources?.requests?.storage },
      ]}
    />
  )
}

function EventsTab({ detail }: { detail: WorkspaceDetail }) {
  const events = detail.events ?? []
  return (
    <div className="event-list">
      {events.map((event, index) => (
        <article className="event-card" key={`${event.reason}-${index}`}>
          <strong>{event.reason}</strong>
          <span>{event.type}</span>
          <p>{event.message}</p>
        </article>
      ))}
    </div>
  )
}

function errorMessage(caught: unknown) {
  if (caught instanceof ApiError && caught.requestId) {
    return `${caught.message}（Request ID: ${caught.requestId}）`
  }
  if (caught instanceof Error) {
    return caught.message
  }
  return '操作失败'
}
