export type WorkspaceDraft = {
  access: {
    hostname?: string
    ingressClassName?: string
    nodePort?: number
    tlsEnabled: boolean
    tlsSecretName?: string
    type: 'Ingress' | 'NodePort'
  }
  advanced: {
    env: Array<{ name: string; value: string }>
    healthMode: 'Compatible' | 'Standard'
    nodeSelector?: string
    runtimeClassName?: string
  }
  image: {
    pullPolicy: string
    repository: string
    templateRef?: string
  }
  metadata: {
    createNamespace: boolean
    name: string
    namespace: string
  }
  resources: {
    cpuLimit: string
    cpuRequest: string
    gpuCount: number
    memoryLimit: string
    memoryRequest: string
  }
  storage: {
    claimName?: string
    mode: 'existing' | 'new' | 'none'
    size: string
    storageClassName: string
  }
}

export const defaultWorkspaceDraft: WorkspaceDraft = {
  access: {
    type: 'NodePort',
    tlsEnabled: false,
  },
  advanced: {
    env: [],
    healthMode: 'Compatible',
  },
  image: {
    pullPolicy: 'IfNotPresent',
    repository: '',
  },
  metadata: {
    createNamespace: false,
    name: '',
    namespace: 'default',
  },
  resources: {
    cpuLimit: '2',
    cpuRequest: '500m',
    gpuCount: 0,
    memoryLimit: '4Gi',
    memoryRequest: '1Gi',
  },
  storage: {
    mode: 'new',
    size: '20Gi',
    storageClassName: 'ebs-ssd',
  },
}
