import { api } from '../../api/client'
import type { WorkspaceDraft } from './schema'

export type WorkspacePhase = 'Degraded' | 'Failed' | 'Pending' | 'Running' | 'Stopped' | string

export type WorkspaceSummary = {
  accessType?: string
  displayName?: string
  gpu?: {
    count?: number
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

export type WorkspaceAction = 'rebuild' | 'reset-password' | 'restart' | 'start' | 'stop'

export type WorkspaceTemplate = {
  metadata: { name: string }
  spec: {
    access?: { type?: 'Ingress' | 'NodePort' }
    defaultResources?: {
      cpuLimit?: string
      cpuRequest?: string
      memoryLimit?: string
      memoryRequest?: string
    }
    defaultStorageSize?: string
    healthMode?: 'Compatible' | 'Standard'
    image?: { repository?: string }
    resources?: {
      cpuLimit?: string
      cpuRequest?: string
      memoryLimit?: string
      memoryRequest?: string
    }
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

export function previewWorkspace(draft: WorkspaceDraft) {
  return api.post<{ yaml: string }>('/api/workspaces/preview', draftToRequest(draft))
}

export function createWorkspace(draft: WorkspaceDraft) {
  return api.post<unknown>('/api/workspaces', draftToRequest(draft))
}

function draftToRequest(draft: WorkspaceDraft) {
  return {
    metadata: draft.metadata,
    spec: {
      access:
        draft.access.type === 'Ingress'
          ? {
              hostname: draft.access.hostname,
              ingressClassName: draft.access.ingressClassName,
              port: 6901,
              tlsSecretName: draft.access.tlsSecretName,
              type: 'Ingress',
            }
          : {
              nodePort: draft.access.nodePort,
              port: 6901,
              type: 'NodePort',
            },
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
      resources: {
        cpuLimit: draft.resources.cpuLimit,
        cpuRequest: draft.resources.cpuRequest,
        gpu: {
          count: draft.resources.gpuCount,
          resourceName: 'nvidia.com/gpu',
        },
        memoryLimit: draft.resources.memoryLimit,
        memoryRequest: draft.resources.memoryRequest,
      },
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
    },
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
