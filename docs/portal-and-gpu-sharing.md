# 统一门户与 GPU 共享

这份文档覆盖两件事：

1. 让 100+ 个工作区从**一个入口**进入，不再一人一个 NodePort；
2. 让多个会话**共享**同一张 GPU。

## 1. 统一门户

### 数据通路

```text
用户浏览器
  │  https://<portal>/d/<ns>/<name>?t=<签名令牌>     ← 一次性兑换
  ▼
kasm-manager（LoadBalancer，TLS 在进程内终结）
  │  Set-Cookie: __Secure-kasm_grant; Path=/desktop/<ns>/<name>/
  │  302 → /desktop/<ns>/<name>/
  ▼
kasm-manager 反向代理
  │  剥掉 /desktop/<ns>/<name> 前缀，注入 Basic 认证
  ▼
https://<name>.<ns>.svc.cluster.local:6901   ← ClusterIP，无 NodePort
```

关键点：

- 工作区 `access.type: Portal` → Service 是 ClusterIP，不占用任何 NodePort。
- KasmVNC 的**静态资源**按当前目录相对解析，所以会话必须以尾斜杠结尾提供。
- KasmVNC 的 **WebSocket 不是**相对解析的，必须靠 `?path=` 覆盖，见下。
- VNC 口令由代理注入，终端用户全程看不到，也无法通过自带 `Authorization` 头绕过（代理会先删掉再重设）。

### `?path=` 不能省：客户端不会自己推断 WebSocket 地址

KasmVNC 客户端用它自己的 `host` / `port` / `path` 三个设置拼 WebSocket URL，**不看当前页面路径**。
`path` 默认是 `"websockify"`，于是它永远去连 `wss://<门户>/websockify` —— 那是门户的根路径，
不是代理路由，请求根本到不了工作区。

这个故障极具迷惑性：静态资源是相对路径，**页面能完整渲染出 KasmVNC 界面**，只有 WebSocket 断掉，
看起来像 KasmVNC 或反代坏了。服务端 curl 手工测 `/desktop/<ns>/<name>/websockify` 又是正常的 101，
更容易把人带偏。判断依据是看工作区 Pod 的日志里**有没有 `Connections: accepted`** —— 没有就说明
请求压根没到。

所以会话 URL 必须带上覆盖参数（`PortalDesktopPathWithQuery()` 负责拼）：

```text
/desktop/<ns>/<name>/?path=desktop/<ns>/<name>/websockify
```

注意 `path` 的值**不带前导斜杠**，它是相对于 origin 根的。

三个入口都会补上它：`status.url`、`/d/` 兑换后的 302、以及直接访问
`/desktop/<ns>/<name>/` 时的规范化重定向（让手工复制的 URL 和书签也能用）。

### 访问链接与授权边界

访问链接是一段 HMAC 签名的令牌，签名用的密钥由 `SESSION_SIGNING_KEY` 派生（标签 `kasm-manager/workspace-grant/v1`），**与会话令牌的密钥不同**，因此管理员会话令牌不能当作工作区授权使用，反之亦然。

授权范围严格限定在单个工作区：

- 令牌里带 `namespace` + `name`，代理逐请求校验 `Authorizes(namespace, name)`；
- 兑换后种下的 Cookie `Path` 精确到 `/desktop/<ns>/<name>/`，浏览器只会在该工作区的路径下回传；
- 因此一个浏览器可以同时持有多个工作区的授权，且任何一个都无法访问另一个（返回 403）。

有效期由 `KasmClusterConfig.spec.portal.accessLinkTTL` 控制，默认 12 小时。链接过期后在管理台重新生成即可。

管理员自己的会话同样可以直接访问 `/desktop/...`，无需签名链接。但要注意两点：

- 管理员会话有 **15 分钟空闲超时**。桌面流量不经过控制台 API，所以代理会在转发时顺带续期，
  否则用着用着就会被踢。
- 会话或链接过期后再打开桌面 URL，浏览器看到的是一个**中性的"访问已过期"提示页**，
  子资源和 API 请求仍然返回干净的 403。
  这个页面刻意不提控制台、不带任何链接：拿着桌面链接的是终端用户不是管理员，
  把他们弹到管理员登录页既解决不了问题（他们需要的是新链接不是密码），
  也把不该给他们看的界面推到了面前。

**发给终端用户的一定是 `/d/...?t=` 访问链接，不是 `/desktop/...` 裸地址** —— 后者需要
grant cookie 或管理员会话，直接发出去对方只会看到 403 或被弹回登录页。

### 多客户端共享同一桌面：不要试图用 `shared=0` 关掉

KasmVNC 默认 `--shared`：多个客户端可以同时连同一个桌面。副作用是新客户端接入会触发帧缓冲
重新协商，已连接的那个会看到**画面撕裂**，严重时被动重连。排查时如果看到这种现象，先确认是不是
有第二个客户端（另一个标签页、别人拿了同一条链接、或者你自己的测试脚本）连在上面：

```bash
kubectl logs -n <ns> <pod> | grep "Connections:" | tail
# accepted 减去 closed 就是当前活跃的观看端数量
```

#### 更正：`shared=0` 之前的结论是错的

早先记录过"`?shared=0` 的语义是独占接入、服务端直接拒绝新客户端"。**那个结论是实验被污染得出的**——
当时 `VNCOPTIONS` 里还开着 `-NeverShared=1`，是它导致了拒绝，与客户端的 `shared` 标志无关。

Xvnc 的实际参数语义（`Xvnc -help`）：

```
DisconnectClients - Disconnect existing clients if an incoming connection is
                    non-shared. If combined with NeverShared then new
                    connections will be refused while there is a client active
                    (default=1)
NeverShared       - Never treat incoming connections as shared (default=0)
```

也就是说：

| NeverShared | 客户端 shared | 结果 |
|---|---|---|
| 1 | 任意 | **拒绝新连接**（`Server is already in use`） |
| 0 | 1（KasmVNC 客户端默认） | 共享，两人同时看同一桌面 |
| 0 | 0 | **新连接踢掉旧连接** ← 想要的独占语义 |

要实现"独占且后来者胜出"，正确做法是 `NeverShared=0` + 把客户端补丁成发 `shared=0`，
依赖默认开启的 `DisconnectClients`。用 `-NeverShared=1` 实现独占是错的。

#### `-NeverShared=1` 会把瞬态僵尸放大成硬锁死

2026-08-14 线上实测的完整链路：

1. 用户浏览器无声消失（切网、合盖、进程被杀），没有发 FIN
2. 浏览器→代理 的连接死了，但**代理→工作区 的上游 TCP 连接仍是 ESTABLISHED**，
   Xvnc 认为还有客户端连着
3. 入站 TCP keepalive（30s 探测 × ~9 次）约 **5 分钟**后回收掉这条上游连接，**这部分是有效的**
4. 但在这 5 分钟窗口里，`-NeverShared=1` 让所有重连尝试都被拒绝——
   包括用户本人、换链接、换代理副本，全部 `Server is already in use`

排查时用这两条区分「僵尸锁死」和「有人正常使用」：

```bash
# 该 Pod 是否在拒绝新连接
kubectl logs -n <ns> <pod> --since=30m | grep -c "already in use"
# 是否真有人在看（10 秒内新增的编码帧数，0 表示无人）
kubectl exec -n <ns> <pod> -- bash -c \
  'L=$(ls -t $HOME/.vnc/*.log|head -1); A=$(grep -c SoftwareEncoder $L); sleep 10; echo $(($(grep -c SoftwareEncoder $L)-A))'
```

**只有「有拒绝记录 且 编码帧数为 0」才是僵尸**。只看 ESTABLISHED 连接数会误判正在用的桌面，
照着它去批量重启会把真实用户踢下线。

死连接除 keepalive 外没有其他自动回收。Xvnc 支持 `IdleTimeout` / `MaxIdleTime`（当前均未设置），
需要更快回收可以通过挂载 `/etc/kasmvnc/kasmvnc.yaml` 打开，代价是长时间无输入的真实用户也会被断开。
临时恢复手段是在控制台点该工作区的「重启」，或等约 5 分钟自愈。

### 运维可见性：会话日志、无流量标注、节点告警

三件事解决的是同一个问题——**系统此前不记录自己发生过什么**。
排查那次「随机掉线」时，空闲超时、CPU 争抢、租约过期、带宽被逐一怀疑又逐一排除，
最后才发现是磁盘被镜像塞满触发驱逐。这不需要更聪明的推断，只需要有记录。

**1. 会话日志**（`internal/server/session_log.go`）
每次占座、被拒、结束、被顶替都会写一行结构化日志：

```bash
kubectl logs -n kasm-manager-system -l app.kubernetes.io/name=kasm-manager --tail=500 \
  | grep "desktop session"
# workspace=default/lowlat-09 outcome=refused holder=a1b2c3d4 client=1.2.3.4
```

`holder` 只保留前 8 位。它本身是浏览器的座位令牌，完整记录等于把一份可重放的凭据写进日志。

**2. 无流量标注 + 「释放占用」**（`/ops/{ns}/`）
座位被占不等于有人在用。管理页现在按**流量**区分两者：
心跳每 30 秒上报这段时间流上是否有字节流动，写进租约的 `kasm.wellspiking.ai/last-traffic`；
超过 5 分钟没有字节的座位标成「使用中（无流量 N 分钟）」，并可按此筛选。

对这类座位点「释放占用」即可——它只删租约，**不动桌面**，
浏览器里开着的东西原样保留。这是此前唯一手段（重启，丢掉桌面内容）的更轻替代。
若对方其实还在，其下一次心跳会重新占回一个空闲桌面，代价为零。

字节计数发生在 WebSocket 升级**之后**，所以是挂在 `Hijack()` 上而不是 `Write()` 上——
连接一旦被 hijack，`ResponseWriter` 就再也看不到任何东西。
包装器必须通过 `ResponseController` 取 Hijacker，不能直接类型断言：
请求到达代理时已被中间件包过一层，只暴露 `Unwrap()`，直接断言会让每一条桌面流在升级瞬间断掉。

**3. 节点告警**（控制台顶部横幅）
`DiskPressure` / 节点 NotReady 记为 critical——kubelet 不会等，它直接驱逐运行中的 Pod，
对本服务而言就是桌面在人手底下消失；内存与 PID 压力记为 warning。
横幅挂在框架层而不是单独的健康页：**没人看的信号不算信号**。
查询失败时横幅什么都不显示——分不清「没有告警」和「问不到」的横幅，只会训练人忽略它。

### 部署要求

| 项 | 说明 |
|---|---|
| TLS | 必须开。浏览器在非安全源上拒绝 `Secure` Cookie，并会限制剪贴板等能力 |
| NetworkPolicy | 必须放行 manager 到工作区 Pod 的 6901 出向，否则代理直接不通（`networkPolicy.allowWorkspaceEgress`） |
| 副本数 | 代理是无状态的，`replicaCount` 可以按带宽扩；controller 由 leader election 保证单活。**但 HTTP 服务必须显式退出 leader 选举**，见下 |
| 长连接 | 桌面流是长连接，代理会逐连接清掉 server 的读写 deadline；反代依赖 `ResponseController`，中间件的 ResponseWriter 包装必须实现 `Unwrap()` |
| **必须关掉 HTTP/2** | 见下 |

### 多副本：HTTP 服务必须退出 leader 选举

controller-runtime 对不实现 `LeaderElectionRunnable` 的 Runnable **默认要求 leader 选举**。
这对 reconcile 循环是对的，对 HTTP 服务是错的 —— 门户和反代必须在**每个**副本上都监听。

一旦漏掉，症状极具迷惑性：三个 Pod 全是 `1/1 Running`，但只有 leader 那个真正开了端口，
负载均衡把 2/3 的流量发给端口关闭的后端，表现为**间歇性连不上**。

`cmd/main.go` 用 `server.APIRunnable{}` 注册 HTTP 服务，它实现了
`NeedLeaderElection() bool { return false }`。

配套的一点同样重要：**就绪探针必须探真正对外服务的端口**。
默认模板探的是 controller-runtime 的 `--health-probe-bind-address`（8081），
那个端口在 API 监听没起来时照样是通的，所以探针会把死后端标成 Ready。
Chart 里已改成探 `http` 端口（启用 TLS 时 scheme 为 HTTPS）。

自查：

```bash
for ip in $(kubectl -n kasm-manager-system get pods -o jsonpath='{range .items[*]}{.status.podIP}{"\n"}{end}'); do
  echo -n "$ip "; curl -sk -o /dev/null -w "%{http_code}\n" https://$ip:8443/readyz
done
# 每个副本都必须是 200
```

### 为什么 TLS 监听必须关掉 HTTP/2

WebSocket 握手依赖 HTTP/1.1 的 `Connection: Upgrade`，而这个头在 HTTP/2 里是非法的、会被丢弃。
Go 的 `ListenAndServeTLS` **默认开启 h2**，一旦浏览器协商到 h2，代理转发出去的就是个普通 GET，
KasmVNC 返回 404，页面表现为「无法连接到服务器」—— 但静态资源是正常加载的，所以很容易误判成
KasmVNC 或代理逻辑的问题。

`cmd/main.go` 在启用 TLS 时调用 `server.DisableHTTP2()`（把 `TLSNextProto` 设成非 nil 的空 map）。
每个会话就是一条长连接，h2 的多路复用在这里没有任何价值。

自查：

```bash
echo | openssl s_client -connect <portal>:443 -alpn h2,http/1.1 2>/dev/null | grep ALPN
# 必须是 http/1.1；如果是 h2，桌面一定连不上
```

另外排查 WebSocket 时注意：KasmVNC 要求握手带 `Sec-WebSocket-Protocol: binary`，
用 curl 手工验证时漏掉这个头会得到 404，与 h2 的症状一模一样，容易误导。

## 2. GPU 共享（VKE mGPU）

### 前置：节点必须打标

mGPU addon 装上还不够。`ek8s-gpu-agent` / `ek8s-gpu-exporter` 的 nodeAffinity 要求节点带
`vke.node.gpu.schedule=mgpu`；标签不对时两个 DaemonSet 的 `desired` 是 0，节点上也不会出现
`vke.volcengine.com/mgpu-core` 和 `mgpu-memory`。

```bash
kubectl label node <gpu-node> vke.node.gpu.schedule=mgpu --overwrite
```

同一个标签要在 VKE 控制台的**节点池配置**里也改一遍，否则节点池扩容出来的新节点不会继承，新节点上的 GPU 工作区会一直 Pending。

验证：

```bash
kubectl get ds -n kube-system | grep ek8s
kubectl get nodes -o custom-columns=\
NAME:.metadata.name,\
CORE:.status.allocatable.'vke\.volcengine\.com/mgpu-core',\
MEM:.status.allocatable.'vke\.volcengine\.com/mgpu-memory'
```

### 工作区怎么声明

```yaml
resources:
  gpu:
    mode: Shared      # None | Exclusive | Shared
    cores: 3          # 算力占比，1-100；留空用集群默认
    memoryMiB: 700    # 显存 MiB；留空用集群默认
```

`Shared` 时 builder 写入 `vke.volcengine.com/mgpu-core` 和 `mgpu-memory` 两个扩展资源；
`Exclusive` 时仍写 `nvidia.com/gpu`。没写 `mode` 的历史工作区按 `count > 0` 推断，行为不变。

### 硬件 3D：三个变量缺一不可

kasmweb 镜像走 VirtualGL。`/dockerstartup/vnc_startup.sh` 的判断是：

```sh
elif [ -f /opt/VirtualGL/bin/vglrun ] && [ ! -z "${KASM_EGL_CARD}" ] && [ ! -z "${KASM_RENDERD}" ] \
     && [ -w "${KASM_RENDERD}" ] && [ -w "${KASM_EGL_CARD}" ] ; then
```

两个设备路径必须**存在且可写**，否则静默退回软件渲染（SwiftShader），日志里只会看到
`Starting XFCE` 而不是 `Starting XFCE with VirtualGL`。

在 VKE mGPU 上实测（`ecs.xni3c.5xlarge` + RTX 4090 D）：

| 变量 | 值 | 不设会怎样 |
|---|---|---|
| `NVIDIA_DRIVER_CAPABILITIES` | `all` | 不含 `graphics` 时不挂 DRM 节点 |
| `NVIDIA_VISIBLE_DEVICES` | `all` | **mGPU agent 把它留空**，运行时不挂 `/dev/dri`，硬件加速直接没了 |
| `KASM_EGL_CARD` | `/dev/dri/card1` | 判断不过，退回软渲染 |
| `KASM_RENDERD` | `/dev/dri/renderD128` | 同上 |

第二行是最容易踩的坑：镜像里 `NVIDIA_VISIBLE_DEVICES` 默认是空字符串，mGPU agent 也不填，
结果 `/dev/dri` 整个目录都不存在。设成 `all` **不会**放大切片 —— 实测容器内
`nvidia-smi` 仍然只报 `2048 MiB`（申请值），显存隔离由 mGPU 层保证。

注意设备号是 `card1` 不是 `card0`。换机型或换驱动版本后要重新确认：

```bash
kubectl exec -n <ns> <pod> -- ls -l /dev/dri
kubectl exec -n <ns> <pod> -- nvidia-smi --query-gpu=memory.total --format=csv
kubectl logs -n <ns> <pod> | grep -i virtualgl
```

`nvidia.com/gpu` 与 mGPU 在同一节点上**互斥**：节点打上 `vke.node.gpu.schedule=mgpu`
后，`nvidia.com/gpu` 的 allocatable 会变成 0，该节点不再能跑独占 GPU 的工作区。

## 3. 容量

三台 `ecs.xni3c.5xlarge` 合计约 **66 vCPU / 270 GiB / 73 GiB 显存**，Pod 上限 91/节点。

每张卡实测暴露 `mgpu-core: 100`（算力百分比）和 `mgpu-memory: 24564`（MiB）。

| 档位 | CPU req | 内存 req | 算力 | 显存 | 受限于 | 大致席位 |
|---|---|---|---|---|---|---|
| `chromium` | 500m | 2Gi | 3 | 700 MiB | 算力 100/3 | ~33/卡，共 ~99 |
| `chromium-heavy` | 2 | 6Gi | 20 | 6144 MiB | 算力 100/20 | ~5/卡，共 ~15 |

### 实测性能（3M 点 WebGL 点云，1600×900）

在 `ecs.xni3c.5xlarge` + RTX 4090 D 上实测，页面自报帧率：

| 档位 | 算力切片 | 帧率 | GPU 利用率 | 显存占用 |
|---|---|---|---|---|
| `chromium`（标准） | `cores: 3` | **~26 fps** | 50% | 61 / 700 MiB |
| `chromium-heavy` | `cores: 20` | **~60 fps**（vsync 封顶） | 21% | 57 / 6144 MiB |

WebGL renderer 两档都是
`ANGLE (NVIDIA, Vulkan 1.3.277 (NVIDIA GeForce RTX 4090 D), NVIDIA)`，
确认走的是硬件而不是 SwiftShader/llvmpipe。

显存换算：300 万点的顶点数据约 36 MB，实测总占用 61 MiB。所以 700 MiB 的标准档
大约能装下 3000-5000 万点级别的点云；再大就要换 `chromium-heavy`。

三点必须记住：

1. **算力占比是先到的限制，不是显存。** 标准档 700 MiB 只用掉 24564 的 1/35，但 `cores: 3`
   已经吃掉 100 的 3/100 —— 每卡 33 席封顶。想多排席位就调小 `cores`，不是调小显存。
2. **CPU 和内存紧随其后。** 模板默认值如果调回 `2000m / 4Gi`，同样的三台节点只排得下约 33 席。
3. **700 MiB 显存对大点云是不够的。** 遇到 OOM 就把该用户换成 `chromium-heavy`，或者扩节点。

## 4. 升级顺序（CRD 必须先手动更新）

`helm upgrade` **不会**更新 `crds/` 下的 CRD，只有首次 `helm install` 会装。本次改动新增了
`spec.portal`、`spec.sharedGPU` 和 GPU 的 `mode/cores/memoryMiB` 字段，不先更新 CRD 的话
API Server 会把这些字段直接裁掉，表现为"配置写进去了但完全不生效"。

```bash
kubectl apply -f charts/kasm-manager/crds/
helm upgrade --install kasm-manager charts/kasm-manager \
  -n kasm-manager-system -f deploy/values-vke-portal.yaml
```

## 5. 从 NodePort 迁移到 Portal

```bash
kubectl patch kasmworkspace <name> -n <ns> --type=merge \
  -p '{"spec":{"access":{"type":"Portal","nodePort":0}}}'
```

controller 会把 Service 重建成 ClusterIP 并清掉 nodePort，`status.url` 随之变成
`<portal.baseURL>/desktop/<ns>/<name>/`。建议分批做，每批验证后再继续；迁移期间 NodePort 与
Portal 两种工作区可以并存。
