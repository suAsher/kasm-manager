import { api } from '../../api/client'
import type { WorkspaceDraft } from './schema'

export type WorkspacePhase = 'Degraded' | 'Failed' | 'Pending' | 'Running' | 'Stopped' | string

export type WorkspaceSummary = {
  accessType?: string
  /** When the most recently issued access link expires. Absent if none issued. */
  accessLinkExpiresAt?: string
  displayName?: string
  /**
   * When the last viewer disconnected. Absent means the desktop has never been
   * opened, which is different from having been idle a long time.
   */
  lastSessionAt?: string
  gpu?: {
    cores?: number
    count?: number
    memoryMiB?: number
    mode?: string
    resourceName?: string
  }
  image: string
  name: string
  namespace: string
  nodeName?: string
  nodePort?: number
  phase?: WorkspacePhase
  resources?: {
    cpuRequest?: string
    memoryRequest?: string
  }
  restartCount?: number
  /** Live desktop occupancy. Absent when nobody is connected. */
  session?: {
    active: boolean
    lastSeen?: string
    startedAt?: string
  }
  url?: string
}

export type WorkspaceFilters = {
  accessType?: string
  gpu?: boolean
  image?: string
  namespace?: string
  phase?: string
}

export type WorkspaceDetail = {
  events?: KubernetesEvent[]
  pod?: {
    metadata?: { name?: string }
    spec?: { nodeName?: string }
    status?: { phase?: string }
  }
  pvc?: {
    metadata?: { name?: string }
    spec?: {
      resources?: { requests?: { storage?: string } }
      storageClassName?: string
    }
  }
  service?: {
    spec?: { ports?: Array<{ nodePort?: number; port?: number }> }
  }
  workspace: {
    metadata: { name: string; namespace: string }
    spec?: {
      access?: { hostname?: string; nodePort?: number; port?: number; type?: string }
      image?: { repository?: string }
      resources?: {
        cpuLimit?: string
        cpuRequest?: string
        gpu?: { count?: number; resourceName?: string }
        memoryLimit?: string
        memoryRequest?: string
      }
      storage?: { enabled?: boolean; size?: string; storageClassName?: string }
    }
    status?: {
      conditions?: WorkspaceCondition[]
      nodeName?: string
      phase?: WorkspacePhase
      podName?: string
      restartCount?: number
      url?: string
    }
  }
}

export type WorkspaceCondition = {
  message?: string
  reason?: string
  status?: string
  type?: string
}

export type KubernetesEvent = {
  message?: string
  reason?: string
  type?: string
}

export type WorkspaceCredentials = {
  password: string
  username: string
}

/** A signed, time-limited URL an end user opens to reach one workspace. */
export type AccessLink = {
  expiresAt: string
  name: string
  namespace: string
  url: string
}

export type WorkspaceAction = 'rebuild' | 'reset-password' | 'restart' | 'start' | 'stop'

export type TemplateResources = {
  cpuLimit?: string
  cpuRequest?: string
  gpu?: {
    cores?: number
    count?: number
    memoryMiB?: number
    mode?: 'Exclusive' | 'None' | 'Shared'
  }
  memoryLimit?: string
  memoryRequest?: string
}

export type WorkspaceTemplate = {
  metadata: { name: string }
  spec: {
    access?: { type?: 'Ingress' | 'LoadBalancer' | 'NodePort' | 'Portal' }
    /** Carries per-template tuning such as VNCOPTIONS and MAX_FRAME_RATE. */
    defaultEnv?: Array<{ name: string; value: string }>
    defaultResources?: TemplateResources
    defaultStorageSize?: string
    description?: string
    healthMode?: 'Compatible' | 'Standard'
    image?: { repository?: string }
    resources?: TemplateResources
    storage?: { enabled?: boolean; size?: string; storageClassName?: string }
  }
}

export type PersistentVolumeClaim = {
  metadata: { name: string; namespace: string }
  spec?: {
    resources?: { requests?: { storage?: string } }
    storageClassName?: string
  }
}

export type NamespaceSummary = {
  name: string
  phase?: string
}

export type BatchCreateWorkspaceResult = {
  workspaces: Array<{
    metadata?: { name?: string; namespace?: string }
  }>
}

export function listWorkspaces(filters: WorkspaceFilters) {
  const params = new URLSearchParams()
  if (filters.namespace) {
    params.set('namespace', filters.namespace)
  }
  if (filters.phase) {
    params.set('phase', filters.phase)
  }
  if (filters.image) {
    params.set('image', filters.image)
  }
  if (filters.accessType) {
    params.set('accessType', filters.accessType)
  }
  if (filters.gpu) {
    params.set('gpu', 'true')
  }
  const query = params.toString()
  return api.get<WorkspaceSummary[]>(`/api/workspaces${query ? `?${query}` : ''}`)
}

export function getWorkspace(namespace: string, name: string) {
  return api.get<WorkspaceDetail>(
    `/api/workspaces/${encodeURIComponent(namespace)}/${encodeURIComponent(name)}`,
  )
}

export function workspaceAction(namespace: string, name: string, action: WorkspaceAction) {
  return api.post<{ action: string; name: string; namespace: string }>(
    `/api/workspaces/${encodeURIComponent(namespace)}/${encodeURIComponent(name)}/actions/${action}`,
    {},
  )
}

export function deleteWorkspace(namespace: string, name: string) {
  return api.delete<{ name: string; namespace: string; pvcRetained: boolean }>(
    `/api/workspaces/${encodeURIComponent(namespace)}/${encodeURIComponent(name)}`,
  )
}

export function getWorkspaceCredentials(namespace: string, name: string) {
  return api.get<WorkspaceCredentials>(
    `/api/workspaces/${encodeURIComponent(namespace)}/${encodeURIComponent(name)}/credentials`,
  )
}

export function createAccessLink(namespace: string, name: string, subject?: string) {
  return api.post<AccessLink>(
    `/api/workspaces/${encodeURIComponent(namespace)}/${encodeURIComponent(name)}/access-link`,
    { subject },
  )
}

/** A signed link that lets a coordinator watch and restart one namespace. */
export type OperatorLink = {
  expiresAt: string
  namespace: string
  url: string
}

/**
 * Mints a management link for a namespace.
 *
 * ttlHours is optional; the server applies the cluster default when it is
 * omitted and clamps anything beyond its own ceiling.
 */
export function createOperatorLink(namespace: string, ttlHours?: number) {
  return api.post<OperatorLink>(`/api/operator-links/${encodeURIComponent(namespace)}`, {
    subject: 'coordinator',
    ttlHours,
  })
}

export function createAccessLinks(
  workspaces: Array<{ name: string; namespace: string }>,
  subject?: string,
) {
  return api.post<AccessLink[]>('/api/workspaces/access-links', { subject, workspaces })
}

export function getWorkspaceLogs(namespace: string, name: string) {
  return api.get<{ logs: string }>(
    `/api/workspaces/${encodeURIComponent(namespace)}/${encodeURIComponent(name)}/logs`,
  )
}

export function listTemplates() {
  return api.get<WorkspaceTemplate[]>('/api/templates')
}

export function listVolumes(namespace?: string) {
  const query = namespace ? `?namespace=${encodeURIComponent(namespace)}` : ''
  return api.get<PersistentVolumeClaim[]>(`/api/volumes${query}`)
}

export function listNamespaces() {
  return api.get<NamespaceSummary[]>('/api/namespaces')
}

export function previewWorkspace(draft: WorkspaceDraft) {
  return api.post<{ yaml: string }>('/api/workspaces/preview', draftToRequest(draft, false))
}

export function createWorkspace(draft: WorkspaceDraft) {
  return api.post<unknown>('/api/workspaces', draftToRequest(draft, true))
}

export function batchCreateWorkspaces(draft: WorkspaceDraft) {
  return api.post<BatchCreateWorkspaceResult>(
    '/api/workspaces/batch',
    draftToBatchRequest(draft, true),
  )
}

function draftToRequest(draft: WorkspaceDraft, includeCredentials: boolean) {
  const request = {
    metadata: draft.metadata,
    spec: draftToSpec(draft),
  }
  return withCredentials(request, draft, includeCredentials)
}

function draftToBatchRequest(draft: WorkspaceDraft, includeCredentials: boolean) {
  const request = {
    metadata: {
      count: draft.batch.count,
      createNamespace: draft.metadata.createNamespace,
      namePrefix: draft.batch.namePrefix,
      namespace: draft.metadata.namespace,
      startIndex: draft.batch.startIndex,
    },
    spec: draftToSpec(draft),
  }
  return withCredentials(request, draft, includeCredentials)
}

function draftToSpec(draft: WorkspaceDraft) {
  const access = draftToAccess(draft)

  return {
    access,
    env: draft.advanced.env,
    healthMode: draft.advanced.healthMode,
    image: {
      pullPolicy: draft.image.pullPolicy,
      repository: draft.image.repository,
    },
    podOptions: {
      homeMountPath: '/home/kasm-user',
      shmSize: '1Gi',
    },
    resources: draftToResources(draft),
    scheduling: {
      nodeSelector: nodeSelectorFromDraft(draft.advanced.nodeSelector),
      runtimeClassName: draft.advanced.runtimeClassName,
    },
    storage:
      draft.storage.mode === 'none'
        ? { enabled: false }
        : draft.storage.mode === 'existing'
          ? { enabled: true, existingClaimName: draft.storage.claimName }
          : {
              enabled: true,
              size: draft.storage.size,
              storageClassName: draft.storage.storageClassName,
            },
  }
}

function draftToAccess(draft: WorkspaceDraft) {
  switch (draft.access.type) {
    case 'Ingress':
      return {
        hostname: draft.access.hostname,
        ingressClassName: draft.access.ingressClassName,
        port: 6901,
        tlsSecretName: draft.access.tlsSecretName,
        type: 'Ingress',
      }
    case 'LoadBalancer':
      return { port: 6901, type: 'LoadBalancer' }
    case 'NodePort':
      return { nodePort: draft.access.nodePort, port: 6901, type: 'NodePort' }
    default:
      // Portal workspaces stay on a ClusterIP and are reached through the
      // manager, so they must not carry a node port.
      return { port: 6901, type: 'Portal' }
  }
}

function draftToGPU(draft: WorkspaceDraft) {
  switch (draft.resources.gpuMode) {
    case 'Exclusive':
      return {
        count: draft.resources.gpuCount || 1,
        mode: 'Exclusive',
        resourceName: 'nvidia.com/gpu',
      }
    case 'Shared':
      return {
        cores: draft.resources.gpuCores || undefined,
        memoryMiB: draft.resources.gpuMemoryMiB || undefined,
        mode: 'Shared',
      }
    default:
      return { mode: 'None' }
  }
}

function draftToResources(draft: WorkspaceDraft) {
  const resources: Record<string, unknown> = {
    gpu: draftToGPU(draft),
  }
  addQuantity(resources, 'cpuLimit', draft.resources.cpuLimit)
  addQuantity(resources, 'cpuRequest', draft.resources.cpuRequest)
  addQuantity(resources, 'memoryLimit', draft.resources.memoryLimit)
  addQuantity(resources, 'memoryRequest', draft.resources.memoryRequest)
  return resources
}

function addQuantity(target: Record<string, unknown>, key: string, value: string) {
  const trimmed = value.trim()
  if (trimmed !== '') {
    target[key] = trimmed
  }
}

function nodeSelectorFromDraft(value: string | undefined) {
  if (!value) {
    return undefined
  }
  const [key, selectorValue] = value.split('=')
  if (!key || !selectorValue) {
    return undefined
  }
  return { [key.trim()]: selectorValue.trim() }
}

function withCredentials<T extends Record<string, unknown>>(
  request: T,
  draft: WorkspaceDraft,
  includeCredentials: boolean,
) {
  if (!includeCredentials || draft.credentials.mode !== 'custom') {
    return request
  }
  return {
    ...request,
    credentials: {
      mode: 'Custom',
      password: draft.credentials.password,
    },
  }
}
