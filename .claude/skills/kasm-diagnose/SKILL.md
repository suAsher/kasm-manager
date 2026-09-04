---
name: kasm-diagnose
description: Work out why a Kasm desktop is slow, frozen, black, or unreachable — separates the KasmVNC deadlock from public-bandwidth starvation from a stopped workspace, using measurements rather than guesses. Use when a user reports 卡 / 卡顿 / 延迟 / 黑屏 / 打不开 / 连接中 on a desktop, or asks why desktops are dropping.
---

# 排查桌面故障

**每一类症状都有一个能一眼分辨的测量值。** 不要凭症状描述猜——这个项目上因为猜错
方向反复返工过好几次。

## 先定位到具体桌面

```bash
export KUBECONFIG=~/.kube/config
NS=default; NAME=cpu-05
POD=$(kubectl get pods -n $NS -l kasm.wellspiking.ai/workspace=$NAME \
  --field-selector status.phase=Running -o jsonpath='{.items[0].metadata.name}')
```

## 决策树

### 第一步：工作区在不在跑

```bash
kubectl get kasmworkspace -n $NS $NAME -o jsonpath='{.spec.desiredState} {.status.phase}{"\n"}'
```

`Stopped` → 正常现象（闲置 4 小时自动停）。用户点链接会自动启动，约 11 秒。
不用手动干预。

### 第二步：Xvnc 是不是死锁了（黑屏、完全不动）

```bash
kubectl exec -n $NS $POD -- bash -c 'cat /proc/$(pgrep -x Xvnc)/wchan'
```

| 值 | 含义 |
|---|---|
| `ep_poll` | 正常事件循环 |
| **`unix_wait_for_peer`** | **死锁**，X 主循环卡住，画面永不更新 |

死锁时的迷惑之处：**进程活着、端口应答、健康探针通过、Pod 一直 Ready、restartCount=0**。
所有常规指标都说健康。

v0.13.0 起会在约 2 分钟内自愈（靠分方向流量检测）。手动重启：

```bash
kubectl annotate kasmworkspace -n $NS $NAME \
  "kasm.wellspiking.ai/restartedAt=$(date -u +%Y-%m-%dT%H:%M:%SZ)" --overwrite
```

### 第三步：帧率和带宽（卡、涩、延迟高）

```bash
kubectl exec -n $NS $POD -- bash -c \
  'L=$(ls -t $HOME/.vnc/*.log|head -1); A=$(grep -c SoftwareEncoder "$L");
   T1=$(cat /sys/class/net/eth0/statistics/tx_bytes); sleep 12;
   B=$(grep -c SoftwareEncoder "$L"); T2=$(cat /sys/class/net/eth0/statistics/tx_bytes);
   echo "$(( (B-A)/12 )) fps  $(( (T2-T1)*8/12/1000000 )) Mbps";
   grep -o "FRAME TOTAL TIME: [0-9]* ms" "$L" | tail -3'
```

| 读数 | 结论 |
|---|---|
| 0 fps + 用户正在操作 | 死锁，回第二步 |
| 0 fps + 用户没操作 | 正常（画面没变就不编码） |
| **10-15 fps、2-4 Mbps、编码 7-12ms** | **公网带宽被瓜分**——服务端画得飞快但发不出去 |
| 帧率正常但用户仍说卡 | 查用户本地网络/机器，服务端没问题 |

带宽结论的验算：`200 Mbps ÷ 当前并发会话数` ≈ 每人实测值，就是它。

```bash
kubectl get lease -n kasm-manager-system -l kasm.wellspiking.ai/lease=desktop-session --no-headers | wc -l
```

再去 CLB 监控看**「出方向限速丢包速率」**，非零就是打满的铁证（均值曲线不会显示满，
因为拥塞控制会主动退让）。

### 第四步：节点层面

```bash
kubectl top nodes
kubectl get nodes -o jsonpath='{range .items[*]}{.metadata.name}{" Disk="}{.status.conditions[?(@.type=="DiskPressure")].status}{" Mem="}{.status.conditions[?(@.type=="MemoryPressure")].status}{"\n"}{end}'
```

历史上两次大面积掉线都在这里：镜像塞满磁盘触发驱逐、100 台常驻桌面吃满内存。
控制台顶部横幅也会报。

### 第五步：会话侧

```bash
kubectl get lease -n kasm-manager-system -l kasm.wellspiking.ai/workspace=$NAME \
  -o jsonpath='{range .items[*]}holder={.spec.holderIdentity} renew={.spec.renewTime} traffic={.metadata.annotations.kasm\.wellspiking\.ai/last-traffic}{"\n"}{end}'
```

- 有租约但 `traffic` 很久不动 → 浏览器已经走了，座位没释放。管理页有「释放占用」
- 没租约但用户说连着 → 他连的是别的桌面

会话日志（谁在什么时候连了哪台）：

```bash
kubectl logs -n kasm-manager-system -l app.kubernetes.io/name=kasm-manager --tail=500 | grep "desktop session"
```

## 回溯历史

Xvnc 日志保留数小时，可以还原用户报障时段的真实帧率：

```bash
kubectl exec -n $NS $POD -- bash -c \
  'grep SoftwareEncoder $(ls -t $HOME/.vnc/*.log|head -1) | grep -oE "^ ?[0-9-]+ [0-9]{2}" | uniq -c'
```

每小时几百帧 = 那段时间画面几乎静止。

## 不要用的方法

- **容器里的无头 Chromium**：对任何 URL 都返回 `ERR_INTERNET_DISCONNECTED`，
  连 `file:///etc/hostname` 都是。它的输出既不能证明策略生效也不能证明网络通，
  曾经据此做出两次错误判断
- **只看 ESTABLISHED 连接数**判断"有没有人在用"：会把正在用的桌面误判成僵尸
- **ping**：只能证明延迟，证明不了吞吐。12ms 的线路照样可能被挤满
