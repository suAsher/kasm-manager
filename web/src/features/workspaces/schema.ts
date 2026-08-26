export type WorkspaceDraft = {
  access: {
    hostname?: string
    ingressClassName?: string
    nodePort?: number
    tlsEnabled: boolean
    tlsSecretName?: string
    type: 'Ingress' | 'LoadBalancer' | 'NodePort' | 'Portal'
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
  batch: {
    count: number
    enabled: boolean
    namePrefix: string
    startIndex: number
  }
  credentials: {
    mode: 'custom' | 'random'
    password: string
  }
  metadata: {
    createNamespace: boolean
    name: string
    namespace: string
  }
  resources: {
    cpuLimit: string
    cpuRequest: string
    gpuCores: number
    gpuCount: number
    gpuMemoryMiB: number
    gpuMode: 'Exclusive' | 'None' | 'Shared'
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
    type: 'Portal',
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
  batch: {
    count: 1,
    enabled: false,
    namePrefix: '',
    startIndex: 1,
  },
  credentials: {
    mode: 'random',
    password: '',
  },
  metadata: {
    createNamespace: false,
    name: '',
    namespace: 'default',
  },
  resources: {
    cpuLimit: '',
    cpuRequest: '',
    gpuCores: 0,
    gpuCount: 0,
    gpuMemoryMiB: 0,
    gpuMode: 'None',
    memoryLimit: '',
    memoryRequest: '',
  },
  storage: {
    mode: 'none',
    size: '20Gi',
    storageClassName: 'ebs-ssd',
  },
}
