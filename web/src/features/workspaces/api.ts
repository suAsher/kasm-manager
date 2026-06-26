import { api } from '../../api/client'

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
