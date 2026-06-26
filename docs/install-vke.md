# Kasm Manager VKE 部署说明

这份文档只写“怎么部署起来”。运维、扩容、故障处理看 [operations.md](operations.md)。

## 你要先准备什么

本机需要这些命令：

```bash
kubectl version --client
helm version
go version
openssl version
```

你还需要确认 4 个值：

| 名称 | 示例 | 说明 |
|---|---|---|
| Manager 镜像 | `harbor.example.com/platform/kasm-manager:v0.1.0` | 你构建并推到 Harbor 的管理平台镜像 |
| Kasm 镜像 | `harbor.wellspiking.ai/hub/kasmweb/chromium@sha256:...` | 工作区实际运行的浏览器镜像 |
| StorageClass | `ebs-ssd` | VKE 默认云盘 StorageClass |
| NodePort 段 | `30900-30999` | 需要在安全组放通 |

## 1. 检查 VKE 集群

先跑下面 5 条。能通过再继续。

```bash
kubectl get storageclass ebs-ssd
kubectl get ingressclass
kubectl get nodes -L nvidia.com/gpu.present
kubectl get runtimeclass
kubectl -n kube-system get pods | grep -i nvidia
```

判断方式：

- 只用 CPU：第 3-5 条没有 GPU 也可以先忽略。
- 只用 NodePort：第 2 条没有 IngressClass 也可以先忽略。
- 要用 GPU：必须有 GPU 节点、NVIDIA 插件和对应 RuntimeClass。

## 2. 准备 Manager 镜像

如果你还没有 Manager 镜像，先构建并推送：

```bash
docker build -t harbor.example.com/platform/kasm-manager:v0.1.0 .
docker push harbor.example.com/platform/kasm-manager:v0.1.0
```

如果集群拉 Harbor 需要认证，先在 `kasm-manager-system` 命名空间准备镜像拉取 Secret。Secret 名称建议固定为 `harbor-pull`。

如果你已经有可用 Secret，跳过创建；后面在 `values-vke.yaml` 里引用它。

## 3. 创建管理员 Secret

这个脚本会：

- 让你输入一次管理台登录密码；
- 生成 Argon2id hash；
- 生成 session key；
- 写入 Kubernetes Secret；
- 不把明文密码写到文件里。

```bash
chmod +x scripts/create-admin-secret.sh
scripts/create-admin-secret.sh
```

默认会创建：

```text
namespace: kasm-manager-system
secret:    kasm-manager-admin
username:  admin
```

如果要改命名空间或用户名：

```bash
KASM_MANAGER_NAMESPACE=kasm-manager-system \
KASM_MANAGER_ADMIN_USERNAME=admin \
scripts/create-admin-secret.sh
```

## 4. 写 values-vke.yaml

复制下面内容，新建 `values-vke.yaml`。先用 NodePort 跑通，Ingress/TLS 后面再加。

```yaml
image:
  repository: harbor.example.com/platform/kasm-manager
  tag: v0.1.0
  pullPolicy: IfNotPresent

imagePullSecrets:
  - name: harbor-pull

admin:
  existingSecret: kasm-manager-admin
  createSecret: false

service:
  type: ClusterIP
  port: 80

clusterConfig:
  defaultStorageClass: ebs-ssd
  defaultDiskSize: 20Gi
  defaultShmSize: 1Gi
  nodePortMin: 30900
  nodePortMax: 30999
  externalNodeAddress: "<你的节点公网IP或负载均衡IP>"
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
    defaultResources:
      cpuRequest: 500m
      cpuLimit: "2"
      memoryRequest: 1Gi
      memoryLimit: 4Gi
    defaultStorageSize: 20Gi
```

必须改的地方：

1. `image.repository`
2. `image.tag`
3. `clusterConfig.externalNodeAddress`
4. `imageTemplates[0].image.repository`，如果你不用默认 Chromium 镜像

## 5. 安装

```bash
helm upgrade --install kasm-manager charts/kasm-manager \
  --namespace kasm-manager-system \
  --create-namespace \
  --values values-vke.yaml \
  --wait \
  --timeout 5m
```

检查：

```bash
kubectl -n kasm-manager-system get pod,svc,deploy
kubectl get kasmclusterconfigs.kasm.wellspiking.ai
kubectl get kasmimagetemplates.kasm.wellspiking.ai
```

如果 Pod 是 `Running`，管理平台已经起来了。

## 6. 打开管理台

先用 port-forward 验证：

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
密码: 第 3 步你输入的密码
```

## 7. 创建第一个 Kasm

进入页面后：

1. 点“工作区”。
2. 点“创建工作区”。
3. 选择 `chromium` 模板，或直接填镜像。
4. 存储保持默认 `ebs-ssd`。
5. 访问方式先选 `NodePort`。
6. 点“生成预览”，确认会生成 `KasmWorkspace`、Secret、PVC、Deployment、Service。
7. 点“创建工作区”。

创建完成后，页面会显示访问地址。NodePort 要能访问，VKE 安全组需要放通：

```text
TCP 30900-30999
```

## 8. 如果要启用 Ingress/TLS

先确认集群有 IngressClass：

```bash
kubectl get ingressclass
```

然后把 `values-vke.yaml` 改成：

```yaml
clusterConfig:
  ingressClassName: nginx
  domainSuffix: kasm.example.com
  tlsSecretName: kasm-wildcard-tls
```

注意：

- 平台不会自动创建 DNS。
- TLS Secret 必须存在于工作区所在命名空间。
- 建议先用 NodePort 跑通，再切 Ingress。

## 9. 升级和回滚

升级前备份：

```bash
mkdir -p backup/kasm
kubectl get kasmworkspaces.kasm.wellspiking.ai -A -o yaml > backup/kasm/workspaces.yaml
kubectl get kasmimagetemplates.kasm.wellspiking.ai -o yaml > backup/kasm/templates.yaml
kubectl get kasmclusterconfigs.kasm.wellspiking.ai -o yaml > backup/kasm/cluster-configs.yaml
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

## 10. 常见卡点

| 现象 | 先查什么 |
|---|---|
| 管理台 Pod 起不来 | `kubectl -n kasm-manager-system describe pod <pod>` |
| 镜像拉不下来 | Harbor pull secret、镜像地址、digest 是否存在 |
| 创建工作区后 Pending | `kubectl -n <namespace> describe pod <workspace-pod>` |
| PVC 一直 Pending | `kubectl get storageclass ebs-ssd` |
| NodePort 打不开 | VKE 安全组是否放通 `30900-30999` |
| GPU 调度失败 | NVIDIA 插件、RuntimeClass、GPU 节点余量 |

更详细排障看 [operations.md](operations.md)。
