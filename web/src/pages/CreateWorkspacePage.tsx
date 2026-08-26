import { useMutation, useQuery } from '@tanstack/react-query'
import { type FormEvent, useRef, useState } from 'react'
import { useNavigate } from 'react-router-dom'

import { ApiError } from '../api/client'
import {
  batchCreateWorkspaces,
  createWorkspace,
  listNamespaces,
  listTemplates,
  listVolumes,
  previewWorkspace,
  type WorkspaceTemplate,
} from '../features/workspaces/api'
import { WizardAccess } from '../features/workspaces/WizardAccess'
import { WizardAdvanced } from '../features/workspaces/WizardAdvanced'
import { WizardBasics } from '../features/workspaces/WizardBasics'
import { WizardCompute } from '../features/workspaces/WizardCompute'
import { WizardCredentials } from '../features/workspaces/WizardCredentials'
import { WizardReview } from '../features/workspaces/WizardReview'
import { WizardStorage } from '../features/workspaces/WizardStorage'
import { defaultWorkspaceDraft, type WorkspaceDraft } from '../features/workspaces/schema'

export function CreateWorkspacePage() {
  const navigate = useNavigate()
  const [draft, setDraft] = useState<WorkspaceDraft>(defaultWorkspaceDraft)
  const [previewYaml, setPreviewYaml] = useState('')
  const [showCreateProgress, setShowCreateProgress] = useState(false)
  const [submitError, setSubmitError] = useState('')
  const dirtyFieldsRef = useRef<ReadonlySet<string>>(new Set())

  const templatesQuery = useQuery({
    queryFn: listTemplates,
    queryKey: ['templates'],
  })
  const namespacesQuery = useQuery({
    queryFn: listNamespaces,
    queryKey: ['namespaces'],
  })
  const volumesQuery = useQuery({
    queryFn: () => listVolumes(draft.metadata.namespace),
    queryKey: ['volumes', draft.metadata.namespace],
  })
  const previewMutation = useMutation({
    mutationFn: previewWorkspace,
    onSuccess: (payload) => setPreviewYaml(payload.yaml),
  })
  const createMutation = useMutation({
    mutationFn: submitWorkspaceDraft,
    onSuccess: (_, submittedDraft) => {
      if (submittedDraft.batch.enabled) {
        navigate(`/workspaces?namespace=${encodeURIComponent(submittedDraft.metadata.namespace)}`)
        return
      }
      navigate(
        `/workspaces/${encodeURIComponent(submittedDraft.metadata.namespace)}/${encodeURIComponent(
          submittedDraft.metadata.name,
        )}`,
      )
    },
  })

  const templates = templatesQuery.data ?? []
  const namespaces = namespacesQuery.data ?? []
  const volumes = volumesQuery.data ?? []

  function updateDraft(nextDraft: WorkspaceDraft, dirtyField?: string) {
    const nextDirty = dirtyField
      ? new Set([...dirtyFieldsRef.current, dirtyField])
      : dirtyFieldsRef.current
    dirtyFieldsRef.current = nextDirty
    setShowCreateProgress(false)
    setSubmitError('')
    setDraft((previousDraft) => {
      if (
        dirtyField === 'image.templateRef' &&
        nextDraft.image.templateRef !== previousDraft.image.templateRef
      ) {
        const template = templates.find(
          (candidate) => candidate.metadata.name === nextDraft.image.templateRef,
        )
        return applyTemplateDefaults(nextDraft, template, nextDirty)
      }
      return nextDraft
    })
  }

  async function handlePreview() {
    setSubmitError('')
    const payload = await previewMutation.mutateAsync(draftForPreview(draft))
    setPreviewYaml(payload.yaml)
  }

  async function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setShowCreateProgress(true)
    setSubmitError('')
    try {
      await createMutation.mutateAsync(draft)
    } catch (error) {
      setSubmitError(formatSubmitError(error))
    }
  }

  if (templatesQuery.isLoading || namespacesQuery.isLoading || volumesQuery.isLoading) {
    return (
      <section className="page-stack">
        <div className="empty-state" role="status">
          正在加载创建配置…
        </div>
      </section>
    )
  }

  return (
    <section className="page-stack">
      <div className="page-heading">
        <div>
          <p className="eyebrow">创建</p>
          <h1>创建工作区</h1>
          <p className="muted">选择镜像、资源、访问方式和持久化存储后生成 Kasm Workspace。</p>
        </div>
      </div>
      <form className="workspace-form" noValidate onSubmit={handleSubmit}>
        <div className="wizard-grid">
          <WizardBasics
            draft={draft}
            namespaces={namespaces.map((namespace) => ({ name: namespace.name }))}
            onChange={updateDraft}
            templates={templates.map((template) => ({ name: template.metadata.name }))}
          />
          <WizardCompute draft={draft} onChange={updateDraft} />
          <WizardStorage draft={draft} onChange={updateDraft} volumes={volumes} />
          <WizardAccess draft={draft} onChange={updateDraft} />
          <WizardCredentials draft={draft} onChange={updateDraft} />
          <WizardAdvanced draft={draft} onChange={updateDraft} />
          <WizardReview yaml={previewYaml} />
        </div>
        {previewMutation.error ? (
          <div className="form-error" role="alert">
            {formatSubmitError(previewMutation.error)}
          </div>
        ) : null}
        {submitError ? (
          <div className="form-error" role="alert">
            {submitError}
          </div>
        ) : null}
        {showCreateProgress ? (
          <p role="status">
            {draft.batch.enabled ? `正在批量创建 ${draft.batch.count} 个资源…` : '正在创建资源…'}
          </p>
        ) : null}
        <div className="action-bar">
          <button
            className="ghost-button"
            disabled={previewMutation.isPending}
            onClick={handlePreview}
            type="button"
          >
            {previewMutation.isPending ? '正在生成预览…' : '生成预览'}
          </button>
          <button className="primary-button" disabled={createMutation.isPending} type="submit">
            创建工作区
          </button>
        </div>
      </form>
    </section>
  )
}

function submitWorkspaceDraft(draft: WorkspaceDraft) {
  return draft.batch.enabled ? batchCreateWorkspaces(draft) : createWorkspace(draft)
}

function draftForPreview(draft: WorkspaceDraft): WorkspaceDraft {
  if (!draft.batch.enabled) {
    return draft
  }
  return {
    ...draft,
    metadata: {
      ...draft.metadata,
      name: `${draft.batch.namePrefix}-${draft.batch.startIndex || 1}`,
    },
  }
}

function applyTemplateDefaults(
  draft: WorkspaceDraft,
  template: WorkspaceTemplate | undefined,
  dirtyFields: ReadonlySet<string>,
): WorkspaceDraft {
  if (!template) {
    return draft
  }
  const resources = template.spec.resources ?? template.spec.defaultResources
  return {
    ...draft,
    access: {
      ...draft.access,
      type: dirtyFields.has('access.type')
        ? draft.access.type
        : (template.spec.access?.type ?? draft.access.type),
    },
    advanced: {
      ...draft.advanced,
      // Templates carry tuning such as VNCOPTIONS and MAX_FRAME_RATE; without
      // applying it a "low latency" template would differ from the standard one
      // in name only.
      env: dirtyFields.has('advanced.env')
        ? draft.advanced.env
        : (template.spec.defaultEnv ?? draft.advanced.env),
      healthMode: dirtyFields.has('advanced.healthMode')
        ? draft.advanced.healthMode
        : (template.spec.healthMode ?? draft.advanced.healthMode),
    },
    image: {
      ...draft.image,
      repository: template.spec.image?.repository ?? draft.image.repository,
    },
    resources: {
      ...draft.resources,
      cpuLimit: dirtyFields.has('resources.cpuLimit')
        ? draft.resources.cpuLimit
        : (resources?.cpuLimit ?? draft.resources.cpuLimit),
      cpuRequest: dirtyFields.has('resources.cpuRequest')
        ? draft.resources.cpuRequest
        : (resources?.cpuRequest ?? draft.resources.cpuRequest),
      memoryLimit: dirtyFields.has('resources.memoryLimit')
        ? draft.resources.memoryLimit
        : (resources?.memoryLimit ?? draft.resources.memoryLimit),
      memoryRequest: dirtyFields.has('resources.memoryRequest')
        ? draft.resources.memoryRequest
        : (resources?.memoryRequest ?? draft.resources.memoryRequest),
      // GPU tiers are the main thing that separates a light seat from a point
      // cloud seat, so a template that does not carry them is not a tier.
      gpuMode: dirtyFields.has('resources.gpuMode')
        ? draft.resources.gpuMode
        : (resources?.gpu?.mode ?? draft.resources.gpuMode),
      gpuCores: dirtyFields.has('resources.gpuCores')
        ? draft.resources.gpuCores
        : (resources?.gpu?.cores ?? draft.resources.gpuCores),
      gpuMemoryMiB: dirtyFields.has('resources.gpuMemoryMiB')
        ? draft.resources.gpuMemoryMiB
        : (resources?.gpu?.memoryMiB ?? draft.resources.gpuMemoryMiB),
      gpuCount: dirtyFields.has('resources.gpuCount')
        ? draft.resources.gpuCount
        : (resources?.gpu?.count ?? draft.resources.gpuCount),
    },
    storage: {
      ...draft.storage,
      mode:
        dirtyFields.has('storage.mode') || template.spec.storage?.enabled === undefined
          ? draft.storage.mode
          : template.spec.storage.enabled
            ? 'new'
            : 'none',
      size: dirtyFields.has('storage.size')
        ? draft.storage.size
        : (template.spec.storage?.size ?? template.spec.defaultStorageSize ?? draft.storage.size),
      storageClassName: dirtyFields.has('storage.storageClassName')
        ? draft.storage.storageClassName
        : (template.spec.storage?.storageClassName ?? draft.storage.storageClassName),
    },
  }
}

function formatSubmitError(error: unknown) {
  if (error instanceof ApiError) {
    return error.requestId ? `${error.message}（requestId: ${error.requestId}）` : error.message
  }
  if (error instanceof Error) {
    return error.message
  }
  return '请求失败'
}
