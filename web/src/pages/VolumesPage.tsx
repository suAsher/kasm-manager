import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'

import {
  deleteVolume,
  listVolumes,
  listWorkspaceSummaries,
  resizeVolume,
  type PersistentVolumeClaim,
} from '../features/operations/api'

const retainedLabel = 'kasm.wellspiking.ai/retain-pvc'

export function VolumesPage() {
  const queryClient = useQueryClient()
  const [confirmName, setConfirmName] = useState('')
  const [deleteOpen, setDeleteOpen] = useState(false)
  const [onlyRetained, setOnlyRetained] = useState(false)
  const [remountTarget, setRemountTarget] = useState('')
  const [resizeValue, setResizeValue] = useState('')
  const [selectedKey, setSelectedKey] = useState('')
  const volumesQuery = useQuery({ queryFn: () => listVolumes(), queryKey: ['ops', 'volumes'] })
  const workspacesQuery = useQuery({
    queryFn: listWorkspaceSummaries,
    queryKey: ['workspaces', 'for-volume-remount'],
  })
  const resizeMutation = useMutation({
    mutationFn: ({ volume, size }: { size: string; volume: PersistentVolumeClaim }) =>
      resizeVolume(volume.metadata.namespace, volume.metadata.name, size),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ['ops', 'volumes'] }),
  })
  const deleteMutation = useMutation({
    mutationFn: ({ volume }: { volume: PersistentVolumeClaim }) =>
      deleteVolume(volume.metadata.namespace, volume.metadata.name, confirmName),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ['ops', 'volumes'] }),
  })

  if (volumesQuery.isLoading || workspacesQuery.isLoading) {
    return <div className="empty-state" role="status">正在加载持久化卷…</div>
  }

  const volumes = (volumesQuery.data ?? []).filter(
    (volume) => !onlyRetained || isRetained(volume),
  )
  const selected = selectedKey
    ? volumesQuery.data?.find((volume) => volumeKey(volume) === selectedKey)
    : undefined

  function showDetails(volume: PersistentVolumeClaim) {
    setSelectedKey(volumeKey(volume))
    setResizeValue(volume.spec?.resources?.requests?.storage ?? '')
    setDeleteOpen(false)
    setConfirmName('')
  }

  return (
    <section className="page-stack">
      <div>
        <p className="eyebrow">集群操作</p>
        <h1>持久化卷</h1>
        <p className="muted">查看保留 PVC，执行扩容和删除保护操作。</p>
      </div>
      <div className="filter-bar">
        <label className="checkbox-label">
          <input
            checked={onlyRetained}
            onChange={(event) => setOnlyRetained(event.target.checked)}
            type="checkbox"
          />
          仅保留 PVC
        </label>
      </div>
      <div className="table-panel">
        <table className="dense-table">
          <thead>
            <tr>
              <th>名称</th>
              <th>命名空间</th>
              <th>容量</th>
              <th>StorageClass</th>
              <th>保留</th>
              <th>操作</th>
            </tr>
          </thead>
          <tbody>
            {volumes.map((volume) => (
              <tr key={volumeKey(volume)}>
                <td>{volume.metadata.name}</td>
                <td>{volume.metadata.namespace}</td>
                <td>{volume.spec?.resources?.requests?.storage ?? '—'}</td>
                <td>{volume.spec?.storageClassName ?? '—'}</td>
                <td>{isRetained(volume) ? '是' : '否'}</td>
                <td>
                  <button onClick={() => showDetails(volume)} type="button">
                    详情
                  </button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {selected ? (
        <section className="form-panel">
          <h2>{selected.metadata.name}</h2>
          <p>StorageClass: {selected.spec?.storageClassName ?? '—'}</p>
          <label>
            新容量
            <input onChange={(event) => setResizeValue(event.target.value)} value={resizeValue} />
          </label>
          <button
            className="primary-button"
            onClick={() => resizeMutation.mutate({ size: resizeValue, volume: selected })}
            type="button"
          >
            扩容
          </button>
          <label>
            重新挂载到
            <select
              onChange={(event) => setRemountTarget(event.target.value)}
              value={remountTarget}
            >
              <option value="">不重新挂载</option>
              {(workspacesQuery.data ?? []).map((workspace) => {
                const value = `${workspace.namespace}/${workspace.name}`
                return (
                  <option key={value} value={value}>
                    {value}
                  </option>
                )
              })}
            </select>
          </label>
          {remountTarget ? <p>将重新挂载到 {remountTarget}</p> : null}
          <button className="danger-button" onClick={() => setDeleteOpen(true)} type="button">
            删除 PVC
          </button>
          {deleteOpen ? (
            <div className="credential-card">
              <label>
                输入 PVC 名称确认
                <input
                  onChange={(event) => setConfirmName(event.target.value)}
                  value={confirmName}
                />
              </label>
              <button
                className="danger-button"
                disabled={confirmName !== selected.metadata.name}
                onClick={() => deleteMutation.mutate({ volume: selected })}
                type="button"
              >
                确认删除
              </button>
            </div>
          ) : null}
        </section>
      ) : null}
    </section>
  )
}

function isRetained(volume: PersistentVolumeClaim) {
  return volume.metadata.labels?.[retainedLabel] === 'true'
}

function volumeKey(volume: PersistentVolumeClaim) {
  return `${volume.metadata.namespace}/${volume.metadata.name}`
}
