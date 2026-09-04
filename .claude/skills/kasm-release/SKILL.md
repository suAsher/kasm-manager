---
name: kasm-release
description: Build, test and release kasm-manager to the production VKE cluster — the full path from a working tree to a rolled deployment, including the CRD step Helm skips and the checks that must run first. Use when asked to 发版 / 上线 / 部署 / release / deploy the manager, or to build a new manager image.
---

# 发布 kasm-manager

一个二进制同时是控制器、门户代理和控制台后端，所以「发版」永远是整包的。

## 开始之前

```bash
export PATH="$PWD/.tools/go/bin:$PATH"
export GOCACHE=/tmp/kasm-manager-go-cache
export KUBECONFIG=~/.kube/config
```

构建机是 `root@118.196.147.184`（密钥 `~/.ssh/data-annotation.pem`），
它同时是集群节点之一，`helm` 和 `crane` 都在上面。**本机没有 helm**。

## 1. 全量校验（不通过就不要往下走）

```bash
go test ./api/... ./internal/... -count=1 && go vet ./cmd ./internal/... && npm --prefix web test -- --run
```

三样都要绿。曾经因为用 `;` 连接命令导致失败被吞掉、把坏版本发上线。

## 2. 构建

前端产物要嵌进 Go 二进制，**`cmd/dist` 不会自动更新**，必须手动同步：

```bash
npm --prefix web run build && rm -rf cmd/dist && cp -R web/dist cmd/dist
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags='-s -w' -o /tmp/manager-linux ./cmd
```

漏掉 `cp -R web/dist cmd/dist` 的后果是控制台改动看似发了、实际没生效。

## 3. 打镜像并推送

镜像是 distroless 基础镜像 + 一个静态二进制，用 `crane` 追加一层完成，
不需要 Docker daemon：

```bash
scp -i ~/.ssh/data-annotation.pem /tmp/manager-linux root@118.196.147.184:/tmp/manager-linux
ssh -i ~/.ssh/data-annotation.pem root@118.196.147.184 \
  'TAG=v0.14.0 MANAGER_BINARY=/tmp/manager-linux /tmp/assemble-and-push.sh'
```

版本号按上一版递增；脚本源文件在 `scripts/assemble-and-push.sh`。
**基础镜像永远是 distroless，不是上一个 tag**——否则每发一版就多叠一层二进制。

## 4. 改过 CRD 的话，先手动更新 CRD

Helm **不升级** `crds/` 目录里的 CRD，只在首次安装时创建。

```bash
make manifests   # 改过 api/ 就必须跑
kubectl apply --server-side --force-conflicts -f charts/kasm-manager/crds/
```

跳过这步的症状：`kubectl patch` 写入新字段时被静默丢弃，查半天查不出来。

## 5. 发布

```bash
# 先看有多少人在线，这个数字要写进给用户的汇报里
kubectl get lease -n kasm-manager-system -l kasm.wellspiking.ai/lease=desktop-session --no-headers | wc -l

sed -i '' 's/  tag: v0.13.0/  tag: v0.14.0/' deploy/values-vke-portal.yaml
git add -A && git commit -m "chore: point the portal deployment at v0.14.0"

rsync -az -e "ssh -i $HOME/.ssh/data-annotation.pem" charts deploy root@118.196.147.184:/root/kasm-manager/
ssh -i ~/.ssh/data-annotation.pem root@118.196.147.184 \
  'cd /root/kasm-manager && helm upgrade kasm-manager charts/kasm-manager -n kasm-manager-system \
     -f deploy/values-vke-portal.yaml --wait --timeout 12m'
```

**滚动更新对正在连接的用户是无感知的**：maxSurge 100% / maxUnavailable 0，
旧副本最长排空 30 分钟，桌面流不会被切断。已在生产验证过多次
（会话的 acquireTime 跨版本保持不变）。

## 6. 验证

```bash
kubectl get pods -n kasm-manager-system -l app.kubernetes.io/name=kasm-manager \
  -o jsonpath='{range .items[*]}{.spec.containers[0].image}{"\n"}{end}' | sort | uniq -c
```

新旧副本并存是正常的——旧的在排空长连接，会自己退出。

最后 `git push origin main`。

## 注意

- **发版前先报当前在线会话数**给用户，这是对他们负责
- 桌面镜像（`kasm-chromium`）和 manager 是两套东西，改桌面镜像不走这个流程
- 改 `KasmWorkspace` 的 spec（资源、镜像、策略）会**重启桌面**，不是无感知的，
  要挑时间窗并提前说明
