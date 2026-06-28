import { useMutation, useQuery } from '@tanstack/react-query'
import { useState } from 'react'

import {
  adoptionPlan,
  discoverWorkloads,
  type AdoptionPlan,
  type DiscoveryResult,
} from '../features/operations/api'

export function DiscoveryPage() {
  const [plan, setPlan] = useState<AdoptionPlan | null>(null)
  const [selected, setSelected] = useState<DiscoveryResult | null>(null)
  const [targetName, setTargetName] = useState('')
  const [targetNameError, setTargetNameError] = useState('')
  const query = useQuery({ queryFn: () => discoverWorkloads(), queryKey: ['ops', 'discovery'] })
  const planMutation = useMutation({
    mutationFn: adoptionPlan,
    onSuccess: (payload) => setPlan(payload),
  })

  if (query.isLoading) {
    return <div className="empty-state" role="status">正在扫描可接管资源…</div>
  }

  async function preview(result: DiscoveryResult) {
    const deployment = result.deployment?.metadata?.name
    const namespace = result.deployment?.metadata?.namespace
    if (!deployment || !namespace) {
      return
    }
    const normalizedTargetName = targetName.trim()
    if (!normalizedTargetName) {
      setPlan(null)
      setTargetNameError('请先填写目标工作区名称，例如 browser-1')
      return
    }
    setTargetNameError('')
    setSelected(result)
    await planMutation.mutateAsync({
      confirm: false,
      deployment,
      namespace,
      targetName: normalizedTargetName,
    })
  }

  async function confirmAdoption() {
    const deployment = selected?.deployment?.metadata?.name
    const namespace = selected?.deployment?.metadata?.namespace
    if (!deployment || !namespace || !plan?.resources) {
      return
    }
    const normalizedTargetName = targetName.trim()
    if (!normalizedTargetName) {
      setTargetNameError('请先填写目标工作区名称，例如 browser-1')
      return
    }
    setTargetNameError('')
    await planMutation.mutateAsync({
      confirm: true,
      deployment,
      expectedState: plan.resources,
      namespace,
      targetName: normalizedTargetName,
    })
  }

  return (
    <section className="page-stack">
      <div>
        <p className="eyebrow">集群操作</p>
        <h1>发现与接管</h1>
        <p className="muted">扫描现有 Kasm-like Deployment，接管前先生成只读计划。</p>
      </div>
      <label className="filter-bar">
        目标工作区名称
        <input
          onChange={(event) => {
            setTargetName(event.target.value)
            setTargetNameError('')
          }}
          placeholder="browser-1"
          value={targetName}
        />
      </label>
      {targetNameError ? (
        <div className="form-error" role="alert">
          {targetNameError}
        </div>
      ) : null}
      <div className="table-panel">
        <table className="dense-table">
          <thead>
            <tr>
              <th>Deployment</th>
              <th>镜像</th>
              <th>容器</th>
              <th>端口</th>
              <th>PVC</th>
              <th>状态</th>
              <th>操作</th>
            </tr>
          </thead>
          <tbody>
            {(query.data ?? []).map((result) => {
              const name = result.deployment?.metadata?.name ?? 'unknown'
              return (
                <tr key={`${result.deployment?.metadata?.namespace}/${name}`}>
                  <td>{name}</td>
                  <td>{result.image ?? '—'}</td>
                  <td>{result.containerName ?? '—'}</td>
                  <td>{result.port ?? '—'}</td>
                  <td>{result.persistentVolumeClaims?.join(', ') || '—'}</td>
                  <td>{result.candidate ? '可接管' : result.readOnlyReason}</td>
                  <td>
                    {result.candidate ? (
                      <button onClick={() => preview(result)} type="button">
                        预览接管
                      </button>
                    ) : (
                      '—'
                    )}
                  </td>
                </tr>
              )
            })}
          </tbody>
        </table>
      </div>
      {plan ? (
        <section className="form-panel">
          <h2>接管计划</h2>
          <div className="event-list">
            {(plan.resources ?? []).map((resource) => (
              <div className="event-card" key={`${resource.kind}/${resource.name}`}>
                {resource.kind} {resource.namespace}/{resource.name} rv={resource.resourceVersion}
              </div>
            ))}
          </div>
          {(plan.blockers ?? []).map((blocker) => (
            <p className="form-error" key={blocker}>
              {blocker}
            </p>
          ))}
          <button
            className="primary-button"
            disabled={!plan.resources?.length}
            onClick={confirmAdoption}
            type="button"
          >
            确认接管
          </button>
        </section>
      ) : null}
    </section>
  )
}
