export type WorkspaceDraft = {
  access: {
    hostname?: string
    ingressClassName?: string
    nodePort?: number
    tlsEnabled: boolean
    tlsSecretName?: string
    type: 'Ingress' | 'LoadBalancer' | 'NodePort'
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
    gpuCount: 0,
    memoryLimit: '',
    memoryRequest: '',
  },
  storage: {
    mode: 'none',
    size: '20Gi',
    storageClassName: 'ebs-ssd',
  },
}
