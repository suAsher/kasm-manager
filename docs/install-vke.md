# Kasm Manager VKE 部署步骤

这份文档只写一条清晰主线：

1. 构建并推送 `kasm-manager` 镜像；
2. 同步部署目录到构建/部署机器；
3. 写 `values-vke.yaml`；
4. 用 Helm 部署或升级；
5. 验证管理台和 Kasm 工作区。

> 说明：你需要构建的是 `kasm-manager` 管理平台镜像。`kasmweb/chromium` 是工作区运行用的浏览器镜像，已经在 Harbor 里时不需要重新构建。

## 0. 先确认几个变量

下面的变量按你的环境替换。后面的命令都按这些变量写。

```bash
export SSH_KEY="$HOME/.ssh/data-annotation.pem"
export REMOTE="root@180.158.84.111"
export LOCAL_DIR="/Users/ashersu/Desktop/西井/kasm-manager"
export REMOTE_DIR="/opt/kasm-manager"

export NAMESPACE="kasm-manager-system"
export MANAGER_IMAGE="harbor.wellspiking.ai/platform/kasm-manager"
export MANAGER_TAG="v0.1.1"

# 管理台入口，建议避开工作区 NodePort 段 30900-30999。
export MANAGER_NODEPORT="30880"

# 节点公网 IP。NodePort 模式必须填公网 IP 或可访问的负载均衡 IP。
export EXTERNAL_NODE_ADDRESS="<你的节点公网IP>"
```

本机需要：

```bash
ssh -V
rsync --version
```

构建/部署机器需要：

```bash
docker version
kubectl version --client
helm version
```

构建机还需要能拉到 Dockerfile 里的基础镜像：

```bash
docker pull node:24-alpine
docker pull golang:1.25
docker pull gcr.io/distroless/static-debian12:nonroot
```

如果 `gcr.io/distroless/static-debian12:nonroot` 拉不下来，需要先把这个基础镜像同步到你们 Harbor，或者临时改 Dockerfile 的最终基础镜像地址。

Kubernetes 集群需要：

```bash
kubectl get storageclass ebs-ssd
kubectl get nodes
```

如果要用 GPU，再检查：

```bash
kubectl get nodes -L nvidia.com/gpu.present
kubectl get runtimeclass
kubectl -n kube-system get pods | grep -i nvidia
```

## 1. 同步目录到构建/部署机器

如果你要在远程机器上构建镜像，必须同步整个项目目录，因为 Dockerfile 需要：

- `Dockerfile`
- `go.mod` / `go.sum`
- `api/`
- `cmd/`
- `internal/`
- `web/`
- `charts/`
- `scripts/`

先创建远程目录：

```bash
ssh -i "$SSH_KEY" "$REMOTE" "mkdir -p $REMOTE_DIR"
```

同步完整项目：

```bash
rsync -az --delete \
  -e "ssh -i $SSH_KEY" \
  --exclude ".git" \
  --exclude ".DS_Store" \
  --exclude ".tools" \
  --exclude ".worktrees" \
  --exclude "web/node_modules" \
  --exclude "web/dist" \
  "$LOCAL_DIR/" \
  "$REMOTE:$REMOTE_DIR/"
```

确认远程目录里有这些文件：

```bash
ssh -i "$SSH_KEY" "$REMOTE" "cd $REMOTE_DIR && ls -la && ls charts/kasm-manager scripts Dockerfile"
```

如果你已经在别的地方构建并推送好了 Manager 镜像，只是要 Helm 部署，那么最少同步这些就够：

```bash
ssh -i "$SSH_KEY" "$REMOTE" "mkdir -p $REMOTE_DIR"

rsync -az --delete \
  -e "ssh -i $SSH_KEY" \
  "$LOCAL_DIR/charts" \
  "$LOCAL_DIR/scripts" \
  "$REMOTE:$REMOTE_DIR/"
```

注意：上面目标路径是 `$REMOTE_DIR`，也就是 `/opt/kasm-manager`。不要写成 `root@host:kasm-manager/`，那会同步到 `/root/kasm-manager/`。

## 2. 构建并推送 Manager 镜像

登录远程构建/部署机器：

```bash
ssh -i "$SSH_KEY" "$REMOTE"
```

在远程机器执行：

```bash
cd /opt/kasm-manager

export MANAGER_IMAGE="harbor.wellspiking.ai/platform/kasm-manager"
export MANAGER_TAG="v0.1.1"
```

如果 Harbor 需要登录：

```bash
docker login harbor.wellspiking.ai
```

构建并推送：

```bash
docker build --pull -t "$MANAGER_IMAGE:$MANAGER_TAG" .
docker push "$MANAGER_IMAGE:$MANAGER_TAG"
```

确认镜像能查到：

```bash
docker image inspect "$MANAGER_IMAGE:$MANAGER_TAG" >/dev/null
```

## 3. 创建管理员 Secret

第一次部署前执行一次即可。升级时不需要重复创建，除非你要改管理员密码。

在远程机器执行：

```bash
cd /opt/kasm-manager

export KASM_MANAGER_NAMESPACE="kasm-manager-system"
export KASM_MANAGER_ADMIN_USERNAME="admin"

chmod +x scripts/create-admin-secret.sh
scripts/create-admin-secret.sh
```

脚本会让你输入管理台密码，并创建：

```text
namespace: kasm-manager-system
secret:    kasm-manager-admin
username:  admin
```

验证：

```bash
kubectl -n kasm-manager-system get secret kasm-manager-admin
```

## 4. 写 values-vke.yaml

下面二选一：

- 管理台用 NodePort：看 4.1；
- 管理台用 LoadBalancer：看 4.2。

只要你是 HTTP 访问管理台，`auth.secureCookies` 必须是 `false`。否则浏览器不会保存登录 Cookie，会出现登录后闪烁、反复加载。

### 4.1 管理台使用 NodePort

在远程机器 `/opt/kasm-manager` 下创建 `values-vke.yaml`：

```bash
cd /opt/kasm-manager

cat > values-vke.yaml <<'YAML'
image:
  repository: harbor.wellspiking.ai/platform/kasm-manager
  tag: v0.1.1
  pullPolicy: IfNotPresent

# 如果 Harbor 拉镜像不需要认证，保持 []。
# 如果需要认证，先创建 imagePullSecret，然后改成：
# imagePullSecrets:
#   - name: harbor-pull
imagePullSecrets: []

admin:
  existingSecret: kasm-manager-admin
  createSecret: false

auth:
  # HTTP / NodePort / 普通四层 LoadBalancer 必须是 false。
  # 只有管理台入口已经是 HTTPS 时才改 true。
  secureCookies: false

workspace:
  # 仅在工作区启用 PVC 时使用：initContainer 修正 /home/kasm-user 数据卷权限。
  # 如果 docker.io 拉不通，改成你们 Harbor 里的 busybox 或兼容 shell 镜像。
  permissionInitImage: harbor.wellspiking.ai/library/busybox:1.36

service:
  type: NodePort
  port: 80
  nodePort: 30880
  loadBalancerIP: ""
  loadBalancerSourceRanges: []
  annotations: {}

clusterConfig:
  defaultStorageClass: ebs-ssd
  defaultDiskSize: 20Gi
  defaultShmSize: 1Gi

  # 工作区 NodePort 段。创建 Kasm 工作区选 NodePort 时会用这里。
  nodePortMin: 30900
  nodePortMax: 30999

  # 填你的节点公网 IP 或可访问入口 IP。
  # 工作区 NodePort URL 会按 https://<这个地址>:<工作区NodePort> 生成。
  externalNodeAddress: "<你的节点公网IP>"

  gpuResourceName: nvidia.com/gpu
  gpuRuntimeClassName: ""

  ingressClassName: ""
  domainSuffix: ""
  tlsSecretName: ""

imageTemplates:
  - name: chromium
    description: Chromium workspace
    image:
      repository: harbor.wellspiking.ai/hub/kasmweb/chromium@sha256:511af8e5f326e6eac84e7659a0bca831762d4f1a4effa3d60cd1d72ffe7a3af2
      pullPolicy: IfNotPresent
    healthMode: Compatible
    defaultResources: {}
    defaultStorageSize: 20Gi
YAML
```

必须改：

- `image.repository`
- `image.tag`
- `clusterConfig.externalNodeAddress`
- `workspace.permissionInitImage`，如果集群不能拉 `docker.io/library/busybox`
- `imageTemplates[0].image.repository`，如果你要换 Kasm 浏览器镜像

VKE 安全组需要放通：

```text
TCP 30880
TCP 30900-30999
```

### 4.2 管理台使用 LoadBalancer

如果你希望管理台 Service 自己申请一个云 LB，用这个 values。

```bash
cd /opt/kasm-manager

cat > values-vke.yaml <<'YAML'
image:
  repository: harbor.wellspiking.ai/platform/kasm-manager
  tag: v0.1.1
  pullPolicy: IfNotPresent

imagePullSecrets: []

admin:
  existingSecret: kasm-manager-admin
  createSecret: false

auth:
  # 如果 LB 只是转发 HTTP，保持 false。
  # 如果 LB 已经做 HTTPS 终止，改成 true。
  secureCookies: false

workspace:
  # 仅在工作区启用 PVC 时使用：initContainer 修正 /home/kasm-user 数据卷权限。
  # 如果 docker.io 拉不通，改成你们 Harbor 里的 busybox 或兼容 shell 镜像。
  permissionInitImage: harbor.wellspiking.ai/library/busybox:1.36

service:
  type: LoadBalancer
  port: 80
  nodePort: null
  loadBalancerIP: ""
  loadBalancerSourceRanges: []
  annotations: {}

clusterConfig:
  defaultStorageClass: ebs-ssd
  defaultDiskSize: 20Gi
  defaultShmSize: 1Gi
  nodePortMin: 30900
  nodePortMax: 30999
  externalNodeAddress: "<你的节点公网IP或统一入口IP>"
  gpuResourceName: nvidia.com/gpu
  gpuRuntimeClassName: ""
  ingressClassName: ""
  domainSuffix: ""
  tlsSecretName: ""

imageTemplates:
  - name: chromium
    description: Chromium workspace
    image:
      repository: harbor.wellspiking.ai/hub/kasmweb/chromium@sha256:511af8e5f326e6eac84e7659a0bca831762d4f1a4effa3d60cd1d72ffe7a3af2
      pullPolicy: IfNotPresent
    healthMode: Compatible
    defaultResources: {}
    defaultStorageSize: 20Gi
YAML
```

LoadBalancer 注意点：

- 管理台一个 LB；
- 如果 Kasm 工作区也选择 LoadBalancer，每个工作区还会再申请一个 LB；
- 批量创建很多工作区时，NodePort 更省云资源。

## 5. Helm 部署或升级

在远程机器执行：

```bash
cd /opt/kasm-manager
```

先应用 CRD。首次部署必须执行；升级时也建议执行，避免 CRD 落后：

```bash
kubectl apply -f charts/kasm-manager/crds/
```

部署或升级：

```bash
helm upgrade --install kasm-manager charts/kasm-manager \
  --namespace kasm-manager-system \
  --create-namespace \
  --values values-vke.yaml \
  --wait \
  --timeout 5m
```

检查资源：

```bash
kubectl -n kasm-manager-system get pod,svc,deploy
kubectl get kasmclusterconfigs.kasm.wellspiking.ai
kubectl get kasmimagetemplates.kasm.wellspiking.ai
```

看 rollout：

```bash
kubectl -n kasm-manager-system rollout status deploy/kasm-manager --timeout=5m
```

如果 Pod 没起来：

```bash
kubectl -n kasm-manager-system describe pod -l app.kubernetes.io/name=kasm-manager
kubectl -n kasm-manager-system logs deploy/kasm-manager
```

## 6. 打开管理台

### NodePort 管理台

```text
http://<节点公网IP>:30880
```

### LoadBalancer 管理台

先查外部地址：

```bash
kubectl -n kasm-manager-system get svc kasm-manager
```

看到 `EXTERNAL-IP` 后打开：

```text
http://<EXTERNAL-IP>
```

### 本地 port-forward 验证

如果公网入口还没通，可以先验证服务本身：

```bash
kubectl -n kasm-manager-system port-forward svc/kasm-manager 18080:80
```

浏览器打开：

```text
http://127.0.0.1:18080
```

登录：

```text
用户名: admin
密码: 第 3 步脚本里输入的密码
```

## 7. 创建第一个 Kasm 工作区

在管理台里：

1. 进入“工作区”；
2. 点“创建工作区”；
3. 模板选择 `chromium`；
4. CPU、内存、GPU 按需选择；
5. 存储保持 `ebs-ssd`；
6. 访问方式选择 `NodePort` 或 `LoadBalancer`；
7. 点“生成预览”；
8. 确认 YAML 里有 `KasmWorkspace`、`Secret`、`PVC`、`Deployment`、`Service`；
9. 点“创建工作区”。

工作区访问方式说明：

| 方式 | 适合场景 | 成本/限制 |
|---|---|---|
| NodePort | 多个 Kasm、成本敏感 | 要放通 `30900-30999`，依赖节点公网 IP |
| LoadBalancer | 少量 Kasm、想每个工作区独立公网入口 | 每个工作区可能消耗一个云 LB 和公网 IP |
| Ingress | 有域名和 TLS 体系 | 需要 IngressClass、DNS、TLS Secret |

Kasm 容器自身通常是 HTTPS 6901，所以工作区 URL 是：

```text
https://<IP或域名>:<端口>
```

## 8. 升级流程

以后改代码后，按这个顺序升级：

```bash
# 1. 本机同步到远程
rsync -az --delete \
  -e "ssh -i $SSH_KEY" \
  --exclude ".git" \
  --exclude ".DS_Store" \
  --exclude ".tools" \
  --exclude ".worktrees" \
  --exclude "web/node_modules" \
  --exclude "web/dist" \
  "$LOCAL_DIR/" \
  "$REMOTE:$REMOTE_DIR/"
```

远程执行：

```bash
cd /opt/kasm-manager

export MANAGER_IMAGE="harbor.wellspiking.ai/platform/kasm-manager"
export MANAGER_TAG="v0.1.2"

docker build --pull -t "$MANAGER_IMAGE:$MANAGER_TAG" .
docker push "$MANAGER_IMAGE:$MANAGER_TAG"

# 修改 values-vke.yaml 里的 image.tag 为 v0.1.2 后升级
helm upgrade kasm-manager charts/kasm-manager \
  --namespace kasm-manager-system \
  --values values-vke.yaml \
  --wait \
  --timeout 5m
```

也可以不手改 values，直接覆盖 tag：

```bash
helm upgrade kasm-manager charts/kasm-manager \
  --namespace kasm-manager-system \
  --values values-vke.yaml \
  --set image.tag=v0.1.2 \
  --wait \
  --timeout 5m
```

## 9. 常见问题

| 现象 | 先查什么 |
|---|---|
| Docker build 失败，说找不到 `web/package.json` | 确认 `.dockerignore` 已包含 `web/package.json`、`web/src/**` |
| 镜像拉不下来 | Harbor 地址、tag、镜像拉取 Secret |
| 管理台 Pod 起不来 | `kubectl -n kasm-manager-system describe pod <pod>` |
| 管理台打开后闪烁、反复加载 | HTTP 入口必须 `auth.secureCookies: false` |
| 管理台 NodePort 打不开 | VKE 安全组是否放通 `30880` |
| 工作区 NodePort 打不开 | VKE 安全组是否放通 `30900-30999` |
| LoadBalancer 一直 Pending | VKE 是否允许创建公网 LB、配额、安全组/子网配置 |
| PVC 一直 Pending | `kubectl get storageclass ebs-ssd` |
| GPU 调度失败 | NVIDIA 插件、RuntimeClass、GPU 节点余量 |

## 10. 最小命令清单

如果你已经理解上面步骤，日常只需要这几段。

本机同步：

```bash
ssh -i "$SSH_KEY" "$REMOTE" "mkdir -p $REMOTE_DIR"
rsync -az --delete \
  -e "ssh -i $SSH_KEY" \
  --exclude ".git" \
  --exclude ".DS_Store" \
  --exclude ".tools" \
  --exclude ".worktrees" \
  --exclude "web/node_modules" \
  --exclude "web/dist" \
  "$LOCAL_DIR/" \
  "$REMOTE:$REMOTE_DIR/"
```

远程构建推送：

```bash
cd /opt/kasm-manager
docker build --pull -t harbor.wellspiking.ai/platform/kasm-manager:v0.1.1 .
docker push harbor.wellspiking.ai/platform/kasm-manager:v0.1.1
```

远程部署：

```bash
cd /opt/kasm-manager
kubectl apply -f charts/kasm-manager/crds/
helm upgrade --install kasm-manager charts/kasm-manager \
  -n kasm-manager-system \
  --create-namespace \
  -f values-vke.yaml \
  --wait \
  --timeout 5m
```
