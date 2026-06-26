# VKE 安装手册

本文档用于把 Kasm Manager 安装到火山引擎 VKE。所有命令默认在仓库根目录执行。

## 1. 集群预检

先确认 VKE 具备存储、访问、GPU 与镜像拉取条件：

```bash
kubectl get storageclass ebs-ssd
kubectl get ingressclass
kubectl get nodes -L nvidia.com/gpu.present
kubectl get runtimeclass
kubectl -n kube-system get pods | grep -i nvidia
```

解释：

- `ebs-ssd` 是默认 PVC StorageClass。若名称不同，安装时设置 `clusterConfig.defaultStorageClass`。
- `ingressclass` 为空时只能先用 NodePort，或先安装 Ingress Controller。
- GPU 节点应能看到 `nvidia.com/gpu.present` 或等价标签。
- GPU RuntimeClass 由集群运行时决定，例如 `nvidia`。
- NVIDIA Device Plugin 必须正常运行，否则 GPU Pod 会调度失败。

## 2. 准备 Harbor 拉取 Secret

如果 Kasm 镜像或 Manager 镜像在私有 Harbor，先创建 imagePullSecret：

```bash
kubectl create namespace kasm-manager-system --dry-run=client -o yaml | kubectl apply -f -
AUTH_B64="$(printf '%s:%s' "$HARBOR_USERNAME" "$HARBOR_TOKEN" | base64 | tr -d '\n')"
cat > /tmp/harbor-dockerconfig.json <<EOF
{"auths":{"harbor.example.com":{"auth":"${AUTH_B64}"}}}
EOF
kubectl -n kasm-manager-system create secret generic harbor-pull \
  --from-file=.dockerconfigjson=/tmp/harbor-dockerconfig.json \
  --type=kubernetes.io/dockerconfigjson \
  --dry-run=client -o yaml | kubectl apply -f -
rm -f /tmp/harbor-dockerconfig.json
```

工作区命名空间也需要同名或单独的拉取 Secret：

```bash
kubectl create namespace kasm-workspaces --dry-run=client -o yaml | kubectl apply -f -
AUTH_B64="$(printf '%s:%s' "$HARBOR_USERNAME" "$HARBOR_TOKEN" | base64 | tr -d '\n')"
cat > /tmp/harbor-dockerconfig.json <<EOF
{"auths":{"harbor.example.com":{"auth":"${AUTH_B64}"}}}
EOF
kubectl -n kasm-workspaces create secret generic harbor-pull \
  --from-file=.dockerconfigjson=/tmp/harbor-dockerconfig.json \
  --type=kubernetes.io/dockerconfigjson \
  --dry-run=client -o yaml | kubectl apply -f -
rm -f /tmp/harbor-dockerconfig.json
```

## 3. 生成管理员 Argon2id hash 和 session key

不要把管理员明文写入 values 文件。用交互输入生成 hash：

```bash
read -rsp 'Admin secret: ' ADMIN_SECRET
echo
HASH_DIR="$(mktemp -d)"
cat > "$HASH_DIR/main.go" <<'GO'
package main

import (
	"fmt"
	"io"
	"os"
	"strings"

	"wellspiking.ai/platform/kasm-manager/internal/security"
)

func main() {
	raw, err := io.ReadAll(os.Stdin)
	if err != nil {
		panic(err)
	}
	hash, err := security.HashPassword(strings.TrimSpace(string(raw)))
	if err != nil {
		panic(err)
	}
	fmt.Print(hash)
}
GO
ADMIN_PASSWORD_HASH="$(printf '%s' "$ADMIN_SECRET" | go run "$HASH_DIR/main.go")"
rm -rf "$HASH_DIR"
unset ADMIN_SECRET

SESSION_SIGNING_KEY="$(openssl rand -base64 48)"
```

创建管理员 Secret：

```bash
kubectl -n kasm-manager-system create secret generic kasm-manager-admin \
  --from-literal=ADMIN_USERNAME=admin \
  --from-literal=ADMIN_PASSWORD_HASH="$ADMIN_PASSWORD_HASH" \
  --from-literal=SESSION_SIGNING_KEY="$SESSION_SIGNING_KEY" \
  --dry-run=client -o yaml | kubectl apply -f -
```

## 4. 安装或升级 Helm Chart

准备生产 values，例如 `values-vke.yaml`：

```yaml
image:
  repository: harbor.example.com/platform/kasm-manager
  tag: v0.1.0
  pullPolicy: IfNotPresent

admin:
  existingSecret: kasm-manager-admin
  createSecret: false

clusterConfig:
  defaultStorageClass: ebs-ssd
  defaultDiskSize: 20Gi
  defaultShmSize: 1Gi
  ingressClassName: nginx
  domainSuffix: kasm.example.com
  tlsSecretName: kasm-wildcard-tls
  externalNodeAddress: ""
  nodePortMin: 30900
  nodePortMax: 30999
  gpuResourceName: nvidia.com/gpu
  gpuRuntimeClassName: nvidia

imageTemplates:
  - name: chromium
    description: Standard Chromium workspace
    image:
      repository: harbor.wellspiking.ai/hub/kasmweb/chromium@sha256:511af8e5f326e6eac84e7659a0bca831762d4f1a4effa3d60cd1d72ffe7a3af2
      pullPolicy: IfNotPresent
    healthMode: Compatible
    defaultResources:
      cpuRequest: 500m
      cpuLimit: "2"
      memoryRequest: 1Gi
      memoryLimit: 4Gi
    defaultStorageSize: 20Gi
```

安装：

```bash
helm upgrade --install kasm-manager charts/kasm-manager \
  --namespace kasm-manager-system \
  --create-namespace \
  --values values-vke.yaml \
  --wait \
  --timeout 5m
```

升级前备份 CRD 与现有资源：

```bash
mkdir -p backup/kasm-crds
kubectl get crd -o yaml | grep -A999 'kasm.wellspiking.ai' > backup/kasm-crds/crds.yaml
kubectl get kasmworkspaces.kasm.wellspiking.ai -A -o yaml > backup/kasm-crds/workspaces.yaml
kubectl get kasmimagetemplates.kasm.wellspiking.ai -o yaml > backup/kasm-crds/templates.yaml
kubectl get kasmclusterconfigs.kasm.wellspiking.ai -o yaml > backup/kasm-crds/cluster-configs.yaml
```

升级：

```bash
helm upgrade kasm-manager charts/kasm-manager \
  --namespace kasm-manager-system \
  --values values-vke.yaml \
  --wait \
  --timeout 5m
```

回滚：

```bash
helm history kasm-manager -n kasm-manager-system
helm rollback kasm-manager <REVISION> -n kasm-manager-system --wait --timeout 5m
```

## 5. 访问方式

### NodePort

NodePort 需要在 VKE 节点安全组/防火墙开放平台配置的端口段，例如：

```text
TCP 30900-30999
```

如果节点没有公网 IP，需走负载均衡或 Ingress。

### Ingress + TLS

平台不创建 DNS 记录。你需要：

1. 准备 Ingress Controller 和 IngressClass。
2. 把 `*.kasm.example.com` 或单工作区域名解析到 Ingress 入口。
3. 在工作区命名空间创建 TLS Secret，或配置默认 `clusterConfig.tlsSecretName`。

验证：

```bash
kubectl get ingressclass
kubectl -n kasm-workspaces get ingress
kubectl -n kasm-workspaces get secret kasm-wildcard-tls
```

## 6. VKE EBS RWO 限制

VKE EBS 通常是 `ReadWriteOnce`。同一个 PVC 同一时刻只能挂载到一个节点上的一个工作区 Pod。平台的停止/启动/重建会复用 PVC，但不要把同一个 PVC 并发挂给多个工作区。

## 7. 安装后检查

```bash
kubectl -n kasm-manager-system get deploy,svc,pod
kubectl get kasmclusterconfigs.kasm.wellspiking.ai
kubectl get kasmimagetemplates.kasm.wellspiking.ai
kubectl get kasmworkspaces.kasm.wellspiking.ai -A
```

浏览器访问方式取决于你的暴露方式：

- Ingress：访问管理台域名。
- 临时调试：`kubectl -n kasm-manager-system port-forward svc/kasm-manager 18080:80` 后访问 `http://127.0.0.1:18080`。

## 8. 本地 kind 烟测

```bash
test/e2e/install.sh
source test-results/e2e/browser-env.sh
cd web
npm exec playwright test -- -c ../test/e2e/playwright.config.ts
```
