---
name: kasm-workspaces
description: Create, configure and hand out Kasm desktops — new team namespaces, GPU or CPU tiers, batch access links, browser URL restrictions, and the capacity limits that constrain all of it. Use when asked to 创建桌面 / 加席位 / 给链接 / 限制网址 / 改配置 for workspaces, or to set up a new team.
---

# 管理桌面席位

```bash
export KUBECONFIG=~/.kube/config
export PATH="$PWD/.tools/go/bin:$PATH"
```

## 先算容量

| 约束 | 数值 | 说明 |
|---|---|---|
| **创建席位** | 不限 | 停止的桌面不占任何资源 |
| **同时运行（GPU 档）** | **每卡 16 个 × 8 卡 = 128** | 实测硬上限，与申请的切片大小无关 |
| 同时运行（CPU 档） | 按 cpuRequest 摊，约 21/节点 | |
| 内存 | 每台运行中约 2.4 GiB | 跟有没有人用无关 |
| **同时"用得爽"** | **受公网带宽限制** | 200 Mbps ÷ 并发数 = 每人带宽；24fps 需要约 9 Mbps |

**并发上限由带宽决定，不是由 GPU 或内存决定。** 建席位可以放开手，
但同时在线的人数超过带宽能承载的量，所有人都会卡。

## 新建一个团队

一个团队一个命名空间 —— 管理链接是按命名空间隔离的，A 团队的管理人看不到 B 团队。

```yaml
# /tmp/team.yaml，10 台 GPU 档
apiVersion: v1
kind: Namespace
metadata:
  name: team-x
---
apiVersion: kasm.wellspiking.ai/v1alpha1
kind: KasmWorkspace
metadata:
  name: desk-01
  namespace: team-x
spec:
  access: {port: 6901, type: Portal}
  desiredState: Stopped          # 建完不启动，用户点链接时自动起
  healthMode: HTTP
  image:
    pullPolicy: IfNotPresent
    repository: registry.cn-shanghai.aliyuncs.com/ashersu/kasm-chromium:1.19.0-ll3
  podOptions: {homeMountPath: /home/kasm-user, shmSize: 1Gi}
  resources:
    cpuRequest: "1"              # 不要设 cpuLimit，见下
    memoryRequest: 3Gi
    memoryLimit: 8Gi
    gpu: {mode: Shared, cores: 5, memoryMiB: 1024}
```

**绝对不要设 `cpuLimit`。** 它是内核每 100ms 执行的硬配额，交互式桌面撞上去
就是周期性冻结——实测 29% 的时间片被冻结、24fps 只出得了 6fps。
`cpuRequest` 要设，调度器靠它把负载摊到各节点。

两个档位：

| | 镜像 | GPU | 适合 |
|---|---|---|---|
| **GPU 档** | `kasm-chromium:1.19.0-ll3`（60fps 定制） | `Shared, cores 5, memoryMiB 1024` | 点云、3D、WebGL |
| **CPU 档** | `harbor.wellspiking.ai/hub/kasmweb/chromium`（原版 24fps） | `mode: None` | 2D 图片标注 |

CPU 档不占 GPU 槽位，带宽需求也只有 GPU 档的一半左右。

建完先启一台验证：

```bash
kubectl apply -f /tmp/team.yaml
kubectl patch kasmworkspace -n team-x desk-01 --type=merge -p '{"spec":{"desiredState":"Running"}}'
# 等 60-90 秒（首次拉镜像可能 2 分钟）
kubectl get pods -n team-x -o wide
```

## 签发访问链接

链接是**无状态签名**，服务端不存，丢了只能重签。

```bash
KEY="$(kubectl get secret -n kasm-manager-system kasm-manager-admin \
  -o jsonpath='{.data.SESSION_SIGNING_KEY}' | base64 -d)"

SESSION_SIGNING_KEY="$KEY" go run ./tools/mint-links \
  -base-url https://118.196.147.103 \
  -namespace team-x -subject team-x -days 90 -operator \
  -names "desk-01,desk-02,desk-03"
```

`-operator` 额外签一条**管理链接**（`/ops/team-x`），给团队管理人：只能看自己
命名空间的占用情况、重启、释放占用，看不到凭据也看不到别人的桌面。

输出三列（名称 / 链接 / 过期时间），可以直接写成 CSV 发给对方。
**不要提交进 git**——链接本身就是凭据。

签名密钥**不要打印到终端**，用管道传进环境变量。

## 限制可访问的网址

Chromium 的管理员策略，按域名管控：

```bash
kubectl get kasmworkspace -n team-x -o name | xargs -I{} \
  kubectl patch {} -n team-x --type=merge -p \
  '{"spec":{"browserPolicy":{"blockedURLs":["*"],"allowedURLs":["wellspiking.ai","172.27.0.175:18080"]}}}'
```

**语法陷阱**（踩过）：

- `wellspiking.ai` —— 匹配该域**及其所有子域**（auth、minio-console 都包含）
- `.wellspiking.ai` —— 加个点表示**只匹配该域本身**，子域不匹配
- `[*.]wellspiking.ai` —— **不是这个策略的语法**，匹配不到任何东西，等于白名单为空、全网被封

白名单要覆盖**跳转链路上的所有域名**。标注平台跳 SSO 是最常见的漏网之鱼——
只放行 `spiking.wellspiking.ai` 会让登录跳转撞墙。

改这个会**重启桌面**（策略只在浏览器启动时读一次）。停止状态的桌面改了不会启动，
零打扰；运行中的会滚动重启。**先改一台、让用户点开确认、再推全量。**

## 批量操作

```bash
# 停止（释放内存，PVC 和链接都保留）
kubectl patch kasmworkspace -n team-x desk-01 --type=merge -p '{"spec":{"desiredState":"Stopped"}}'

# 重启（丢掉桌面里开着的标签页）
kubectl annotate kasmworkspace -n team-x desk-01 \
  "kasm.wellspiking.ai/restartedAt=$(date -u +%Y-%m-%dT%H:%M:%SZ)" --overwrite
```

**批量动作前先查有没有人在用**：

```bash
kubectl get lease -n kasm-manager-system -l kasm.wellspiking.ai/lease=desktop-session \
  -o jsonpath='{range .items[*]}{.metadata.labels.kasm\.wellspiking\.ai/workspace-namespace}/{.metadata.labels.kasm\.wellspiking\.ai/workspace}{"\t"}{.metadata.annotations.kasm\.wellspiking\.ai/last-traffic}{"\n"}{end}'
```

`last-traffic` 是几秒前 = 有人正在干活，动它会打断人并丢掉他开着的东西。
先问，别直接动。
