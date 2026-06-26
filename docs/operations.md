# Kasm Manager 运维手册

## 创建新 Kasm

推荐路径是管理台：

1. 登录管理台。
2. 进入“工作区” → “创建工作区”。
3. 选择模板或填写镜像。
4. 配置 CPU、内存、GPU、StorageClass、容量。
5. 选择 NodePort 或 Ingress/TLS。
6. 点击“生成预览”检查 YAML。
7. 点击“创建工作区”。

也可以直接创建 `KasmWorkspace` CR，但不建议日常手写 YAML；平台存在的目的就是把模板、端口、PVC、随机凭据和探针统一托管。

## PVC 恢复与删除

删除工作区默认只删除工作区对象和运行负载，PVC 会保留。恢复步骤：

1. 进入“持久化卷”，确认 PVC 仍存在。
2. 新建工作区。
3. 存储选择“使用已有 PVC”。
4. 选择保留的 PVC。
5. 创建后检查 `/home/kasm-user` 数据。

手动删除 PVC 必须在“持久化卷”页面输入 PVC 名称确认。命令行删除前先确认没有工作区引用：

```bash
kubectl get kasmworkspaces.kasm.wellspiking.ai -A
kubectl -n <namespace> get pvc
kubectl -n <namespace> delete pvc <pvc-name>
```

## 生命周期操作

- 停止：把 `desiredState` 设置为 `Stopped`，释放运行 Pod，PVC 保留。
- 启动：把 `desiredState` 设置为 `Running`，重新拉起 Pod。
- 重启：滚动重启当前 Deployment。
- 重建：删除当前 Pod，由控制器重建，PVC 保留。
- 重置密码：重新生成实例 VNC 凭据，并触发工作区重启。
- 删除：删除工作区对象和运行负载，PVC 默认保留。

## 发现与接管

发现页面只读扫描现有 Deployment。候选条件：

- 容器端口为 `6901` 且镜像匹配配置的 Kasm 前缀；或
- 显式打了 `kasm.wellspiking.ai/discover=true` 标签。

接管流程：

1. 输入目标工作区名称。当前实现要求目标名称与源 Deployment 名称一致。
2. 点击“预览接管”。
3. 检查计划中的 Deployment、Service、Ingress、PVC、Secret 快照。
4. 点击“确认接管”。

确认时会校验 resourceVersion，防止预览后资源被其他人修改。

## 故障诊断

### GPU 调度失败

现象：工作区卡在 Pending，事件包含 `insufficient nvidia.com/gpu`。

检查：

```bash
kubectl get nodes -L nvidia.com/gpu.present
kubectl describe node <gpu-node> | grep -A5 -i allocatable
kubectl get runtimeclass
kubectl -n kube-system get pods | grep -i nvidia
kubectl -n <namespace> describe pod <workspace-pod>
```

处理：

- 确认 VKE GPU 节点池存在可用 GPU。
- 确认 NVIDIA Device Plugin 正常。
- 确认 RuntimeClass 与 `clusterConfig.gpuRuntimeClassName` 一致。
- 降低单实例 GPU 数量或扩容 GPU 节点池。

### PVC 无法绑定或挂载

检查：

```bash
kubectl get storageclass ebs-ssd
kubectl -n <namespace> get pvc
kubectl -n <namespace> describe pvc <pvc-name>
kubectl -n <namespace> describe pod <workspace-pod>
```

处理：

- StorageClass 不存在时修改 `clusterConfig.defaultStorageClass`。
- VKE EBS 是 RWO，确认没有多个 Pod 同时挂载同一个 PVC。
- 容量不足时扩容 PVC，或新建更大的 PVC 后迁移。

### 镜像拉取失败

检查：

```bash
kubectl -n <namespace> describe pod <workspace-pod>
kubectl -n <namespace> get secret harbor-pull
kubectl -n <namespace> get events --sort-by=.lastTimestamp
```

处理：

- 确认镜像 digest/tag 存在。
- 确认 Harbor imagePullSecret 在工作区命名空间存在。
- 确认 Secret 已被模板或工作区配置引用。

### Ingress 不通

检查：

```bash
kubectl get ingressclass
kubectl -n <namespace> get ingress
kubectl -n <namespace> describe ingress <workspace-name>
kubectl -n <namespace> get secret <tls-secret>
```

处理：

- DNS 指向 Ingress Controller 地址。
- `ingressClassName` 与集群实际 IngressClass 一致。
- TLS Secret 在工作区命名空间存在。
- 工作区 Service targetPort 是 `6901`。

### 探针失败或经常断连

检查：

```bash
kubectl -n <namespace> describe pod <workspace-pod>
kubectl -n <namespace> logs <workspace-pod> -c kasm --tail=200
kubectl -n <namespace> get events --sort-by=.lastTimestamp
```

处理：

- 标准镜像：查看 supervisord 是否反复重启 `kasmvnc`、窗口管理器或浏览器。
- 兼容镜像：至少保证 TCP/HTTPS 探针可用。
- 如果端口存在但 VNC 子进程异常，优先使用标准镜像契约。
- 持续健康异常应由 kubelet 重启容器。

## 升级与回滚

升级前备份：

```bash
mkdir -p backup/kasm
kubectl get crd | grep kasm.wellspiking.ai
kubectl get kasmworkspaces.kasm.wellspiking.ai -A -o yaml > backup/kasm/workspaces.yaml
kubectl get kasmimagetemplates.kasm.wellspiking.ai -o yaml > backup/kasm/templates.yaml
kubectl get kasmclusterconfigs.kasm.wellspiking.ai -o yaml > backup/kasm/cluster-configs.yaml
```

升级：

```bash
helm upgrade kasm-manager charts/kasm-manager -n kasm-manager-system -f values-vke.yaml --wait --timeout 5m
```

回滚：

```bash
helm history kasm-manager -n kasm-manager-system
helm rollback kasm-manager <REVISION> -n kasm-manager-system --wait --timeout 5m
```

## 验收标准映射

| # | 验收项 | 自动化或文档覆盖 |
|---|---|---|
| 1 | 管理员无需手写 YAML 创建工作区 | `workspace-lifecycle.spec.ts` 创建流程；创建页单元测试 |
| 2 | CPU、内存、GPU、镜像、PVC、访问方式可配置 | 创建页单元测试；VKE 安装文档 values 示例 |
| 3 | 默认 `ebs-ssd` PVC，Pod 重建后数据保留 | `workspace-lifecycle.spec.ts` PVC 保留/复用；本文档 PVC 恢复 |
| 4 | NodePort 与 Ingress + TLS | `workspace-lifecycle.spec.ts` NodePort 生命周期和 Ingress 预览；VKE 访问文档 |
| 5 | 每实例随机 VNC 密码 | 平台单元测试；`workspace-lifecycle.spec.ts` 显示/重置凭据 |
| 6 | 创建、停止、启动、重启、重建、克隆、删除 | 生命周期 E2E 覆盖创建/停止/启动/重启/删除；详情页单元测试覆盖重建；平台单元测试覆盖克隆 |
| 7 | 删除默认保留 PVC | `workspace-lifecycle.spec.ts` 删除后检查 PVC |
| 8 | 标准镜像子进程恢复和容器重启 | `images/kasm-standard` 健康脚本测试；[standard-image-contract.md](standard-image-contract.md) |
| 9 | 自定义镜像 TCP/HTTPS 健康探测 | fake Kasm fixture；标准镜像契约文档 |
| 10 | 发现并确认接管手工实例 | `adoption.spec.ts` 和平台接管单元测试 |
| 11 | 页面显示 PVC、镜像、调度、Ingress、探针故障原因 | 详情页事件/日志单元测试；本文档故障诊断 |
| 12 | 高风险操作确认和审计 | 详情页删除/重建单元测试；平台审计单元测试 |
| 13 | 覆盖率不低于 80%，关键 E2E 通过 | CI workflow、Go coverage 脚本、Playwright E2E |

## 安全检查清单

- Git 中不得包含管理员明文、VNC 明文或 session key。
- Helm 渲染结果不得包含明文管理员 secret，优先使用 `admin.existingSecret`。
- CRD status 和审计摘要不得写入 VNC 明文。
- 所有写 API 必须经过登录 session 与 CSRF。
- 直接操作 Pod/Secret/PVC 时必须校验标签、命名空间和 owner/adoption 关系。
- 发现流程在确认前只读。
- PVC 删除必须输入名称确认。
- 镜像引用、资源数量、NodePort 范围必须通过校验。
- RBAC 不得使用通配资源或通配动词。
