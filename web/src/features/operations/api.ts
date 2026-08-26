import { api } from '../../api/client'
import type { WorkspaceSummary } from '../workspaces/api'

type Metadata = {
  labels?: Record<string, string>
  name: string
  namespace?: string
}

export type ImageTemplate = {
  metadata: Metadata
  spec: {
    defaultResources?: {
      cpuLimit?: string
      cpuRequest?: string
      memoryLimit?: string
      memoryRequest?: string
    }
    defaultStorageSize?: string
    description?: string
    healthMode?: 'Compatible' | 'Standard' | string
    image: { pullPolicy?: string; repository: string }
  }
}

export type TemplateRequest = {
  name?: string
  spec: ImageTemplate['spec']
}

export type PersistentVolumeClaim = {
  metadata: Metadata & { namespace: string }
  spec?: {
    resources?: { requests?: { storage?: string } }
    storageClassName?: string
  }
}

export type DiscoveryResult = {
  candidate: boolean
  containerName?: string
  deployment?: { metadata?: Metadata & { namespace: string } }
  image?: string
  persistentVolumeClaims?: string[]
  port?: number
  readOnlyReason?: string
  service?: { metadata?: Metadata & { namespace: string } }
}

export type ResourceSnapshot = {
  apiVersion: string
  kind: string
  name: string
  namespace?: string
  resourceVersion: string
  uid: string
}

export type AdoptionPlan = {
  blockers?: string[]
  preservedFields?: string[]
  resources?: ResourceSnapshot[]
  workspace?: {
    metadata?: Metadata
    spec?: { image?: { repository?: string } }
  }
}

export type AdoptionRequest = {
  confirm?: boolean
  deployment: string
  expectedState?: ResourceSnapshot[]
  namespace: string
  targetName: string
}

export type AuditEvent = {
  metadata: { name: string }
  spec: {
    action: string
    actor: string
    object?: { kind?: string; name?: string; namespace?: string }
    requestID?: string
    result: string
    summary?: Record<string, string>
    timestamp?: string
  }
}

export type ClusterSettings = {
  metadata?: { name?: string }
  spec: ClusterSettingsSpec
}

export type ClusterSettingsSpec = {
  defaultStorageClass?: string
  domainSuffix?: string
  gpuResourceName?: string
  gpuRuntimeClassName?: string
  ingressClassName?: string
  nodePortMax?: number
  nodePortMin?: number
  tlsSecretName?: string
}

export type ClusterCapabilities = {
  gpuAllocatable?: number
  gpuResourceName?: string
  ingressClasses?: string[]
  runtimeClasses?: string[]
  storageClasses?: string[]
}

export type NodeAlert = {
  condition: string
  message?: string
  node: string
  severity: 'critical' | 'warning'
  since?: string
}

export function listTemplates() {
  return api.get<ImageTemplate[]>('/api/templates')
}

export function createTemplate(request: TemplateRequest) {
  return api.post<ImageTemplate>('/api/templates', request)
}

export function updateTemplate(name: string, request: TemplateRequest) {
  return api.patch<ImageTemplate>(`/api/templates/${encodeURIComponent(name)}`, request)
}

export function deleteTemplate(name: string) {
  return api.delete<{ name: string }>(`/api/templates/${encodeURIComponent(name)}`)
}

export function listVolumes(namespace?: string) {
  const query = namespace ? `?namespace=${encodeURIComponent(namespace)}` : ''
  return api.get<PersistentVolumeClaim[]>(`/api/volumes${query}`)
}

export function resizeVolume(namespace: string, name: string, size: string) {
  return api.patch<PersistentVolumeClaim>(
    `/api/volumes/${encodeURIComponent(namespace)}/${encodeURIComponent(name)}`,
    { size },
  )
}

export function deleteVolume(namespace: string, name: string, confirmName: string) {
  return api.delete<{ name: string; namespace: string }>(
    `/api/volumes/${encodeURIComponent(namespace)}/${encodeURIComponent(name)}`,
    { confirmName },
  )
}

export function listWorkspaceSummaries() {
  return api.get<WorkspaceSummary[]>('/api/workspaces')
}

export function discoverWorkloads(namespace?: string) {
  const query = namespace ? `?namespace=${encodeURIComponent(namespace)}` : ''
  return api.get<DiscoveryResult[]>(`/api/discovery${query}`)
}

export function adoptionPlan(request: AdoptionRequest) {
  return api.post<AdoptionPlan>('/api/discovery/adopt', request)
}

export function listAuditEvents(limit = 50) {
  return api.get<AuditEvent[]>(`/api/audit-events?limit=${limit}`)
}

export function getSettings() {
  return api.get<ClusterSettings>('/api/settings')
}

export function updateSettings(spec: ClusterSettingsSpec) {
  return api.patch<ClusterSettings>('/api/settings', spec)
}

export function getCapabilities() {
  return api.get<ClusterCapabilities>('/api/cluster/capabilities')
}

export function listNodeAlerts() {
  return api.get<NodeAlert[]>('/api/cluster/node-alerts')
}
