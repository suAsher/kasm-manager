import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useState } from 'react'

import {
  getCapabilities,
  getSettings,
  updateSettings,
  type ClusterSettingsSpec,
} from '../features/operations/api'

const emptySettings: ClusterSettingsSpec = {
  defaultStorageClass: '',
  domainSuffix: '',
  gpuResourceName: '',
  gpuRuntimeClassName: '',
  ingressClassName: '',
  nodePortMax: 0,
  nodePortMin: 0,
  tlsSecretName: '',
}

export function SettingsPage() {
  const queryClient = useQueryClient()
  const [error, setError] = useState('')
  const [form, setForm] = useState<ClusterSettingsSpec>(emptySettings)
  const settingsQuery = useQuery({ queryFn: getSettings, queryKey: ['ops', 'settings'] })
  const capabilitiesQuery = useQuery({
    queryFn: getCapabilities,
    queryKey: ['ops', 'capabilities'],
  })
  const updateMutation = useMutation({
    mutationFn: updateSettings,
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ['ops', 'settings'] }),
  })

  useEffect(() => {
    if (settingsQuery.data?.spec) {
      setForm({ ...emptySettings, ...settingsQuery.data.spec })
    }
  }, [settingsQuery.data])

  if (settingsQuery.isLoading || capabilitiesQuery.isLoading) {
    return <div className="empty-state" role="status">正在加载平台设置…</div>
  }

  const capabilities = capabilitiesQuery.data
  const storageAvailable = capabilities?.storageClasses?.includes(form.defaultStorageClass ?? '')
  const ingressAvailable = capabilities?.ingressClasses?.includes(form.ingressClassName ?? '')
  const runtimeAvailable = capabilities?.runtimeClasses?.includes(form.gpuRuntimeClassName ?? '')

  function updateField(key: keyof ClusterSettingsSpec, value: string | number) {
    setError('')
    setForm({ ...form, [key]: value })
  }

  function save() {
    if ((form.nodePortMin ?? 0) > (form.nodePortMax ?? 0)) {
      setError('NodePort 范围无效')
      return
    }
    updateMutation.mutate(form)
  }

  return (
    <section className="page-stack">
      <div>
        <p className="eyebrow">集群操作</p>
        <h1>平台设置</h1>
        <p className="muted">配置默认存储、访问、GPU 和运行时参数。</p>
      </div>
      <div className="metric-grid">
        <div className="metric-card">{storageAvailable ? 'StorageClass 可用' : 'StorageClass 缺失'}</div>
        <div className="metric-card">{ingressAvailable ? 'IngressClass 可用' : 'IngressClass 缺失'}</div>
        <div className="metric-card">{runtimeAvailable ? 'RuntimeClass 可用' : 'RuntimeClass 缺失'}</div>
        <div className="metric-card">GPU 可用: {capabilities?.gpuAllocatable ?? 0}</div>
      </div>
      <section className="form-panel">
        <label>
          StorageClass
          <input
            onChange={(event) => updateField('defaultStorageClass', event.target.value)}
            value={form.defaultStorageClass ?? ''}
          />
        </label>
        <label>
          NodePort 起始
          <input
            onChange={(event) => updateField('nodePortMin', Number(event.target.value || 0))}
            type="number"
            value={form.nodePortMin ?? 0}
          />
        </label>
        <label>
          NodePort 结束
          <input
            onChange={(event) => updateField('nodePortMax', Number(event.target.value || 0))}
            type="number"
            value={form.nodePortMax ?? 0}
          />
        </label>
        <label>
          域名后缀
          <input
            onChange={(event) => updateField('domainSuffix', event.target.value)}
            value={form.domainSuffix ?? ''}
          />
        </label>
        <label>
          IngressClass
          <input
            onChange={(event) => updateField('ingressClassName', event.target.value)}
            value={form.ingressClassName ?? ''}
          />
        </label>
        <label>
          TLS Secret
          <input
            onChange={(event) => updateField('tlsSecretName', event.target.value)}
            value={form.tlsSecretName ?? ''}
          />
        </label>
        <label>
          GPU Resource
          <input
            onChange={(event) => updateField('gpuResourceName', event.target.value)}
            value={form.gpuResourceName ?? ''}
          />
        </label>
        <label>
          RuntimeClass
          <input
            onChange={(event) => updateField('gpuRuntimeClassName', event.target.value)}
            value={form.gpuRuntimeClassName ?? ''}
          />
        </label>
        {error ? <div className="form-error">{error}</div> : null}
        <button className="primary-button" onClick={save} type="button">
          保存设置
        </button>
      </section>
    </section>
  )
}
