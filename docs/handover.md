# 交接文档

截至 2026-09-04。线上运行中，接手前请先读完「一分钟认识这套系统」和「三条不能踩的线」。

---

## 一分钟认识这套系统

给标注团队提供**浏览器桌面**。用户点一条链接就进入一个跑着 Chromium 的远程桌面，
不需要账号、不需要客户端。

```
用户浏览器
   │ HTTPS/WSS
   ▼
118.196.147.103  (CLB → kasm-manager Service :443)
   │
   ▼
kasm-manager (3 副本)          ← 反向代理 + 控制器，同一个二进制
   │ 校验签名链接、独占座位、转发 WebSocket
   ▼
KasmWorkspace → Deployment → Pod (KasmVNC + Chromium)
```

`kasm-manager` 一个进程干三件事：

1. **Kubernetes 控制器** —— 把 `KasmWorkspace` 这个 CRD 变成 Deployment/Service/ConfigMap
2. **门户反向代理** —— 用户流量的必经之路，做鉴权、座位独占、按需启动、卡死检测
3. **管理控制台** —— React 页面，单独监听一个端口

---

## 三端版本

| 端 | 位置 | 当前版本 | 说明 |
|---|---|---|---|
| **CRD / API** | `api/v1alpha1/` | `kasm.wellspiking.ai/v1alpha1` | 改动必须 `make manifests` 重新生成 |
| **管理端（Go）** | `cmd/`、`internal/` | 镜像 **v0.13.0** | 控制器 + 代理 + 控制台后端，同一个二进制 |
| **控制台（React）** | `web/` | 随管理端一起发版 | 构建产物嵌进 Go 二进制（`cmd/dist`） |
| **Helm Chart** | `charts/kasm-manager/` | `0.1.0` | 版本号一直没动过，靠镜像 tag 区分 |
| **桌面镜像（定制）** | 见下 | `kasm-chromium:1.19.0-ll3` | 60fps 定制版，78 台在用 |
| **桌面镜像（原版）** | 见下 | `kasmweb/chromium`（digest 固定） | 24fps 原版，52 台在用 |

**代码仓库**：`git@github.com:suAsher/kasm-manager.git`，主干 `main`，当前 `ac9ea38`。
**没有打 tag**，线上版本只能靠 `deploy/values-vke-portal.yaml` 里的镜像 tag 追溯。

---

## 线上现状

| 项 | 值 |
|---|---|
| 集群 | 火山引擎 VKE，上海 |
| 节点 | **8 台** GPU 节点（22 vCPU / 88 GiB / 1× RTX 4090D 各一），另有一个虚拟节点 |
| 公网入口 | `118.196.147.103`（CLB `clb-5gq6wu2dul1c73inqlqxovay`），**带宽上限 200 Mbps** |
| 控制台 | NodePort `30443`，`https://118.196.147.184:30443` |
| manager | 命名空间 `kasm-manager-system`，3 副本，Helm release 第 57 版 |
| 席位 | `default` 100 台（52 CPU 档 + 48 GPU 档）、`team-a` 30 台（GPU 档） |
| GPU 上限 | **每卡 16 个容器**，8 卡 = **同时最多 128 台 GPU 桌面**（实测，与申请的切片大小无关） |

### 当前已知的瓶颈（重要）

**公网带宽是现在的第一约束。** 实测：49 个并发会话时，每人只分到 **2-4 Mbps、11-13 fps**，
正好等于 `200 Mbps ÷ 49`。服务端单帧编码只要 7-12 ms（有能力跑 80+ fps），
**不是画不出来，是发不出去**。用户反馈的"标注时卡"就是这个。

要多顺需要多少：24fps 约 9 Mbps/人，60fps 约 14-20 Mbps/人。

---

## 三条不能踩的线

### 1. 桌面不能设 cpuLimit

CPU limit 是内核每 100ms 强制执行的硬配额，超了就冻结进程。
交互式桌面撞上它的表现是**周期性卡死**——实测 29% 的调度周期被冻结、
配置 24fps 实际只出 6fps。

`cpuRequest` 要设（调度器靠它摊平负载），`cpuLimit` 绝对不要。内存 limit 可以留
（内存超限是 OOM 杀单个容器，不像 CPU 那样周期性冻结）。

### 2. 改 CRD 后必须手动更新集群里的 CRD

**Helm 不会升级 `crds/` 目录里的 CRD**，只在首次安装时创建。新增字段后忘了这步，
`kubectl patch` 会静默丢掉新字段。

```bash
kubectl apply --server-side --force-conflicts -f charts/kasm-manager/crds/
```

### 3. 用户可见的改动，先在一台上验证

策略、镜像、资源规格这类改动会滚动重启桌面。曾经因为一个策略文件名写错，
100 台桌面同时打不开标注平台。**先改一台、让用户点开确认、再推全量**——
这条是用事故换来的。

---

## 关键设计（为什么是这样）

### 访问链接是无状态签名

链接形如 `https://118.196.147.103/d/<ns>/<name>?t=<签名>`，用 HMAC 签发，
**服务端不存**。所以：

- 链接丢了只能重签，找不回来
- 换镜像、改配置、删掉重建工作区，链接照常有效（签的是「命名空间 + 名字」）
- 签发工具：`tools/mint-links`（见 skills）

### 座位独占用 Kubernetes Lease

一台桌面同一时刻只允许一个浏览器连接，靠 `kasm-manager-system` 下的 Lease 实现，
90 秒 TTL、每 30 秒续约。**不是靠 Xvnc 自己的 NeverShared**——那个东西会泄漏客户端槽位，
一旦泄漏就永久锁死，只能重启 Pod。租约会自己过期，最坏情况是等一会儿。

### 闲置停止 + 按需启动

一台桌面无论有没有人用都吃约 2.4 GiB 内存，100 台就把节点填满。所以：

- **闲置 4 小时自动停止**（`IDLE_STOP_AFTER=4h`，扫描周期 5 分钟，只在 leader 副本跑）
- **用户打开链接时自动启动**，约 11 秒进入。签名链接就是启动的授权

结果：**创建席位不受限**（停着的不占资源），只有并发受限。

### 卡死自愈

KasmVNC 偶发死锁：X 主循环卡在 `unix_wait_for_peer`，画面停止更新，
但**进程活着、端口应答、健康探针通过、Pod 一直 Ready**。用户看到黑屏或完全卡住。

检测靠**分方向的流量计数**：用户在发输入、服务端零字节回，连续 4 个心跳（约 2 分钟）
→ 自动重启。三种状态分得开：正常使用（双向都有）、安静查看（双向都无，不动它）、
卡死（单向）。

---

## 排障速查

### 用户说"打不开 / 一直转圈"

```bash
# 1. 工作区状态
kubectl get kasmworkspace -n <ns> <name> -o jsonpath='{.spec.desiredState} {.status.phase}{"\n"}'

# 2. Xvnc 是否死锁（ep_poll 正常；unix_wait_for_peer 是死锁）
POD=$(kubectl get pods -n <ns> -l kasm.wellspiking.ai/workspace=<name> \
  --field-selector status.phase=Running -o jsonpath='{.items[0].metadata.name}')
kubectl exec -n <ns> $POD -- bash -c 'cat /proc/$(pgrep -x Xvnc)/wchan'
```

死锁 → 重启（现在会在 2 分钟内自愈，也可手动）：

```bash
kubectl annotate kasmworkspace -n <ns> <name> \
  "kasm.wellspiking.ai/restartedAt=$(date -u +%Y-%m-%dT%H:%M:%SZ)" --overwrite
```

### 用户说"卡、延迟高"

先分清是**卡死**还是**带宽**：

```bash
# 实际帧率和出流量（在桌面 Pod 里跑）
kubectl exec -n <ns> $POD -- bash -c \
  'L=$(ls -t $HOME/.vnc/*.log|head -1); A=$(grep -c SoftwareEncoder "$L");
   T1=$(cat /sys/class/net/eth0/statistics/tx_bytes); sleep 12;
   B=$(grep -c SoftwareEncoder "$L"); T2=$(cat /sys/class/net/eth0/statistics/tx_bytes);
   echo "$(( (B-A)/12 )) fps  $(( (T2-T1)*8/12/1000000 )) Mbps"'
```

- **0 帧 + 用户在操作** → 死锁，重启
- **10-15 fps、2-4 Mbps、编码耗时正常** → 带宽被瓜分，看 CLB 监控的「出方向限速丢包速率」
- **帧数正常但用户仍说卡** → 查用户本地网络和机器

历史帧率可以从日志回溯（日志保留数小时）：

```bash
kubectl exec -n <ns> $POD -- bash -c \
  'grep SoftwareEncoder $(ls -t $HOME/.vnc/*.log|head -1) | grep -oE "^ ?[0-9-]+ [0-9]{2}" | uniq -c'
```

### 节点异常

控制台顶部有横幅（DiskPressure / MemoryPressure / NotReady），
数据来自 `/api/cluster/node-alerts`。历史上两次大面积掉线都是节点压力引起的：
一次磁盘被镜像塞满，一次内存被 100 台常驻桌面吃满。

---

## 还没做的事

| 项 | 状态 |
|---|---|
| **公网带宽** | 200 Mbps 已是瓶颈。提到 500M 是当前最该做的一件事 |
| **降低单会话带宽** | 把定制镜像的 `_maxVideoResolutionX` 从 1920 改回 960（运动时降采样，静止不损失清晰度） |
| **NLB / 多 EIP** | 传统 CLB 且全默认配置。换 NLB 可保留 EIP，顺带拿到真实客户端 IP |
| **域名备案** | 域名已买，未备案。多 IP 轮询和统一入口都以它为前提 |
| **节点池标签** | `vke.node.gpu.schedule=mgpu` 只打在节点上，**没写进节点池配置**，扩容出来的新节点是独占模式 |
| **僵尸租约清理** | 流断得不干净时租约会残留，功能无害但会让"谁在用"的裸查询虚高 |
| **健康探针噪音** | HTTP 探针每 15 秒触发一次 KasmVNC 的认证失败，导致 127.0.0.1 被临时拉黑 |

---

## 相关文档

- [operations.md](operations.md) —— 日常运维操作
- [portal-and-gpu-sharing.md](portal-and-gpu-sharing.md) —— 门户架构、mGPU 共享、部署要求
- [latency-report.md](latency-report.md) —— 帧率/带宽/容量的实测数据
- [install-vke.md](install-vke.md) —— 从零安装
- [standard-image-contract.md](standard-image-contract.md) —— 桌面镜像需要满足什么

## 可执行流程（Claude Code skills）

放在 `.claude/skills/`，在这个仓库里对 Claude Code 说对应的事情就会自动加载：

| skill | 覆盖 |
|---|---|
| **kasm-release** | 校验 → 构建 → 打镜像 → 更新 CRD → helm 发布 → 验证。含 `cmd/dist` 同步、CRD 手动更新这两个容易漏的步骤 |
| **kasm-diagnose** | 卡/黑屏/打不开的分诊树，每一类症状对应一个能一眼分辨的测量值；也记了不该用的方法 |
| **kasm-workspaces** | 建团队、建席位、签链接、限制网址、批量操作，含容量上限和踩过的语法坑 |

不用 Claude Code 的话，这三份 Markdown 本身就是可以照着敲的操作手册。
