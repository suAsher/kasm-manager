import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'

import {
  createTemplate,
  deleteTemplate,
  listTemplates,
  updateTemplate,
  type ImageTemplate,
} from '../features/operations/api'

type TemplateFormState = {
  description: string
  healthMode: 'Compatible' | 'Standard'
  image: string
  mode: 'create' | 'edit'
  name: string
}

const emptyTemplateForm: TemplateFormState = {
  description: '',
  healthMode: 'Compatible',
  image: '',
  mode: 'create',
  name: '',
}

export function TemplatesPage() {
  const queryClient = useQueryClient()
  const [form, setForm] = useState<TemplateFormState | null>(null)
  const query = useQuery({ queryFn: listTemplates, queryKey: ['ops', 'templates'] })
  const saveMutation = useMutation({
    mutationFn: (state: TemplateFormState) => {
      const request = {
        name: state.name,
        spec: {
          description: state.description,
          healthMode: state.healthMode,
          image: { repository: state.image },
        },
      }
      return state.mode === 'create'
        ? createTemplate(request)
        : updateTemplate(state.name, request)
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ['ops', 'templates'] }),
  })
  const deleteMutation = useMutation({
    mutationFn: deleteTemplate,
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ['ops', 'templates'] }),
  })

  if (query.isLoading) {
    return <div className="empty-state" role="status">正在加载模板…</div>
  }

  return (
    <section className="page-stack">
      <div className="page-heading">
        <div>
          <p className="eyebrow">集群操作</p>
          <h1>镜像模板</h1>
          <p className="muted">维护可复用 Kasm 镜像模板和健康检查模式。</p>
        </div>
        <button className="primary-button" onClick={() => setForm(emptyTemplateForm)} type="button">
          新建模板
        </button>
      </div>
      <div className="table-panel">
        <table className="dense-table">
          <thead>
            <tr>
              <th>名称</th>
              <th>镜像</th>
              <th>健康检查</th>
              <th>描述</th>
              <th>操作</th>
            </tr>
          </thead>
          <tbody>
            {(query.data ?? []).map((template) => (
              <tr key={template.metadata.name}>
                <td>{template.metadata.name}</td>
                <td>{template.spec.image.repository}</td>
                <td>
                  <span className="status-badge status-running">
                    {template.spec.healthMode || 'Compatible'}
                  </span>
                </td>
                <td>{template.spec.description || '—'}</td>
                <td>
                  <div className="inline-actions">
                    <button onClick={() => setForm(formFromTemplate(template))} type="button">
                      编辑
                    </button>
                    <button
                      className="danger-outline"
                      onClick={() => deleteMutation.mutate(template.metadata.name)}
                      type="button"
                    >
                      删除
                    </button>
                  </div>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {form ? (
        <section className="form-panel">
          <h2>{form.mode === 'create' ? '新建模板' : `编辑 ${form.name}`}</h2>
          <label>
            模板名称
            <input
              disabled={form.mode === 'edit'}
              onChange={(event) => setForm({ ...form, name: event.target.value })}
              value={form.name}
            />
          </label>
          <label>
            镜像地址
            <input
              onChange={(event) => setForm({ ...form, image: event.target.value })}
              value={form.image}
            />
          </label>
          <label>
            模板描述
            <input
              onChange={(event) => setForm({ ...form, description: event.target.value })}
              value={form.description}
            />
          </label>
          <label>
            健康检查模式
            <select
              onChange={(event) =>
                setForm({ ...form, healthMode: event.target.value as 'Compatible' | 'Standard' })
              }
              value={form.healthMode}
            >
              <option value="Compatible">Compatible</option>
              <option value="Standard">Standard</option>
            </select>
          </label>
          <div className="action-bar">
            <button
              className="primary-button"
              disabled={saveMutation.isPending}
              onClick={() => saveMutation.mutate(form)}
              type="button"
            >
              保存模板
            </button>
          </div>
        </section>
      ) : null}
    </section>
  )
}

function formFromTemplate(template: ImageTemplate): TemplateFormState {
  return {
    description: template.spec.description ?? '',
    healthMode: template.spec.healthMode === 'Standard' ? 'Standard' : 'Compatible',
    image: template.spec.image.repository,
    mode: 'edit',
    name: template.metadata.name,
  }
}
