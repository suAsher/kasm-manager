# Kasm Manager

Kasm Manager 是一个部署在 Kubernetes/VKE 内的单管理员控制台，用 CRD 和 Controller 管理 Kasm 工作区，替代手写 Deployment/Service YAML。

它负责：

- 点击创建 Kasm Workspace，自动生成 Secret、PVC、Deployment、Service、Ingress。
- 每个实例自动生成独立随机 VNC 凭据，界面只在管理员显式点击时显示。
- 支持 CPU、内存、GPU、镜像、StorageClass、容量、NodePort、Ingress/TLS、RuntimeClass、节点选择器。
- 默认保留 PVC；删除工作区不会删除用户数据。
- 支持停止、启动、重启、重建、重置密码、发现与接管已有实例。
- 提供标准 Kasm 镜像契约，用 supervisord 管理子进程，健康异常触发容器重启。

## 组件

```text
api/v1alpha1/          CRD 类型：KasmWorkspace、KasmImageTemplate、KasmClusterConfig、KasmAuditEvent
internal/controller/   Workspace reconcile 与状态投影
internal/platform/     Kubernetes API 服务层
internal/server/       管理 API、认证、CSRF、静态前端
web/                   React 管理台
images/kasm-standard/  标准 Kasm 镜像 overlay
charts/kasm-manager/   Helm Chart
test/e2e/              kind + Playwright E2E
docs/                  VKE 安装与运维手册
```

## 本地验证

```bash
export PATH=/Users/ashersu/Desktop/西井/kasm-manager/.tools/go/bin:$PATH
export GOCACHE=/tmp/kasm-manager-go-cache

go test ./api/... ./cmd ./internal/builders ./internal/diagnostics ./internal/discovery ./internal/metrics ./internal/platform ./internal/security ./internal/server -count=1
go vet ./cmd ./internal/server ./internal/metrics
npm --prefix web test -- --run
npm --prefix web run build
```

## 构建并推送 Manager 镜像

默认推送到 `registry.cn-shanghai.aliyuncs.com/ashersu/kasm-manager`，Docker 构建阶段默认使用华为 SWR 基础镜像镜像源、华为 Go proxy、华为 npm 镜像源。

```bash
docker login registry.cn-shanghai.aliyuncs.com

TAG=v0.1.5 scripts/build-and-push.sh
```

也可以通过 Makefile：

```bash
make release-image TAG=v0.1.5
```

构建成功后脚本会输出对应 Helm 部署命令。常用覆盖项：

```bash
IMAGE_REPOSITORY=registry.cn-shanghai.aliyuncs.com/ashersu/kasm-manager \
TAG=v0.1.5 \
PLATFORM=linux/amd64 \
PUSH_LATEST=true \
scripts/build-and-push.sh
```

浏览器 E2E 需要 kind、Docker、Helm、kubectl、Playwright 浏览器二进制：

```bash
test/e2e/install.sh
source test-results/e2e/browser-env.sh
cd web
npm exec playwright test -- -c ../test/e2e/playwright.config.ts
```

## VKE 安装

见 [docs/install-vke.md](docs/install-vke.md)。

## 日常运维

见 [docs/operations.md](docs/operations.md)。

## 安全边界

- 仅单管理员登录；所有写 API 需要 session + CSRF。
- 管理员口令只以 Argon2id hash 形式进入 Kubernetes Secret。
- Session key 从 Kubernetes Secret 注入，长度至少 32 字节。
- Workspace 的 VNC 凭据由 Controller 生成并写入实例 Secret，不写入 CRD status 或审计摘要。
- 发现流程默认只读；只有管理员确认接管且资源版本匹配时才会写入。
- PVC 删除需要输入 PVC 名称确认。
