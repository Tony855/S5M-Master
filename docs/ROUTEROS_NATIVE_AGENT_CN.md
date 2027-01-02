# RouterOS Agent 部署说明

RouterOS Agent 镜像、导入脚本、支持架构和容器网络适配均由本仓库维护。

- 构建定义：[`agent/Dockerfile.routeros`](../agent/Dockerfile.routeros)
- 镜像构建工作流：[`s5m-agent-image.yml`](../.github/workflows/s5m-agent-image.yml)
- 安装脚本：[`scripts/install-s5m-agent-routeros.rsc`](../scripts/install-s5m-agent-routeros.rsc)
- 通用部署与镜像边界：[`Agent 部署说明`](AGENT-DEPLOYMENT.md)
- 构建矩阵：[`Agent 构建矩阵`](S5M_AGENT_BUILD_MATRIX_CN.md)

当前 RouterOS 目标为 Mihomo-only Agent，不包含 SmartDNS 服务、镜像变体或 SmartDNS ingress 管理。

## 支持范围与前置条件

- RouterOS 7.25.3（脚本默认执行精确版本检查；如需其他版本，必须先审计并调整脚本变量）。
- 容器包已安装，`container` device-mode 已启用，并已完成 RouterOS 要求的物理确认。
- 支持 RouterOS `x86_64`（OCI `linux/amd64`）和 `arm64`；不支持 32 位 `x86` / `arm`。
- 脚本默认使用 `ghcr.io/tony855/s5m-agent-routeros:stable`。测试开发镜像时，将脚本顶部 `imageVersion` 改为 `dev`，前提是 `.github/workflows/s5m-agent-dev-image.yml` 已成功发布最新 `dev` 标签；固定正式版本时可填写已发布的数字版本（例如 `2.4.4`）。脚本接受 `stable`、`dev` 或数字 `X.Y.Z` 标签。下载 dev 分支安装脚本本身不会自动发布 dev 镜像，也不会自动选择 dev 镜像。
- 安装脚本默认选择 RouterOS 内置 `flash/`（若设备以 disk 项暴露）或内置根文件存储；不会自动选择 USB/`disk1`。MikroTik 推荐容器数据放在外接存储，但本部署明确按设备配置使用内置存储。
- 默认容器网段为 `172.30.250.0/24`。自定义时，`subnet`、`gateway`、`containerAddress` 必须保持同一 IPv4 网段及相同前缀；网段必须填写规范网络地址，网关与容器地址必须是不同的可用主机地址。脚本会扫描 RouterOS IPv4 interface addresses（含动态地址）和 IPv4 routes，并按 CIDR 前缀范围检查重叠；算法通过 IPv4 地址与掩码的按位运算判断两个网段是否相交，不构造 `ip-prefix`、不调用 `:parse` 或 `in`；`:toip` 只接收拆分后的 IPv4 地址部分。冲突或 IP 类型转换失败时拒绝安装，不会覆盖现有网络。IPv6 路由不参与此 IPv4 容器网段判断。
- 脚本拒绝覆盖同名容器；对于 Bridge、网关地址、VETH、Bridge Port、NAT 和 `/data` 挂载，会识别安装器此前创建且标记完整的资源，并在配置逐项完全匹配时安全复用，以便从中途失败处继续。任何同名资源若缺少 S5M-Agent 归属标记、参数不一致或无法确认归属，都会停止安装，不修改该资源。脚本不会自动删除、停止或回滚任何网络/容器资源，也不会递归删除目录、持久化数据或部分镜像层。

## 下载并导入

在 RouterOS Terminal 中将下面完整代码块一次性复制、粘贴并执行。使用独立文件名，避免旧文件或缓存造成误判。脚本顶部默认 `:local imageVersion "stable"`。测试开发镜像时，下载后先将其改为 `:local imageVersion "dev"`，并确认 dev 镜像发布工作流成功；固定正式版本时可填写 `X.Y.Z`。标签必须已在 GHCR 发布，不能仅凭变量值推断镜像存在：

```routeros
/tool fetch url="https://raw.githubusercontent.com/Tony855/S5M-Master/main/scripts/install-s5m-agent-routeros.rsc" dst-path=install-s5m-agent-routeros-main.rsc
/import file-name=install-s5m-agent-routeros-main.rsc
```

如需固定到某个已审计提交，将 URL 中的 `dev` 替换为完整 commit SHA；不要在生产安装时依赖会移动的分支引用。上面的命令只下载并运行安装脚本，不会构建或发布镜像。安装结束会输出实际使用的完整镜像引用。

## 中断安装后的安全续装

如果上一次安装在创建网络资源后失败，**不要先删除 Bridge、VETH、NAT、Bridge Port、网关地址或挂载**。修复后的安装器会逐项核验这些资源的 S5M-Agent 注释和配置；完全匹配时复用并继续创建缺失项。遇到同名但参数不同、缺少归属注释或归属不明的资源时会 fail-closed 停止，不会尝试覆盖。

容器若已创建，安装器会核验镜像引用、VETH、挂载列表、有效 root 用户设置（RouterOS 默认 root 或 `user=0:0`）与 `privileged=no`；兼容 RouterOS 对默认值和布尔值的不同文本表示，完全匹配时复用原容器，沿用其 root-dir，并继续检查镜像拉取/启动/健康状态，不会重新创建或替换容器。任何一项不匹配或无法读取都会停止并要求人工检查。持久化目录与部分镜像层始终保留供诊断。

## 安装过程与成功判定

脚本会依次检查 RouterOS 版本、架构、device-mode、所选存储的目录创建/删除可写探针、网段与同名资源；创建专用 Bridge/VETH/NAT 和 `/data` 持久化挂载；添加远程镜像容器时明确设置 `user="0:0"` 与 `privileged=no`；等待容器记录出现、镜像下载/解压结束；再启动容器并最多等待 240 秒，观察 running、healthy、starting、starting-with-healthcheck、unhealthy 与 stopped 状态；只有 healthy 才算启动检查通过，单独 running 会继续等待；健康检查明确失败时保留已创建资源，不自动回滚。安装过程使用同一 RouterOS 用户作用域的全局锁避免并发安装；异常中断可能留下锁变量，按故障处理章节人工核查后清理。安装期间临时设置的全局容器 tmpdir 会在镜像解压完成后恢复原值。

**只有终端最终明确输出 `Container status: running` 才能判定容器已通过 RouterOS 启动健康检查（脚本内部必须先观察到 RouterOS `healthy` 标志）。** RouterOS healthcheck 的 `healthy` 只验证 Agent 控制面 API 可响应，不代表 Mihomo/DNS 数据面已就绪；设备未绑定时注册页面应保持可访问。Preflight 成功、镜像下载开始、出现轮询计数或容器记录存在，都不代表安装完成。

## Mihomo TUN 数据面边界

安装器为新建的 `s5m-agent` 设置 `user="0:0"`、`privileged=no`。RouterOS 7.25.3 实机验证表明，`privileged=yes` 并不等同于 Docker 的 root/`--cap-add` 语义：启用后容器内 `euid` 变为 `32768`，`/run` 属主也变为 UID 32768，s6-overlay 因 `/run` 不属于 root 而以 exit code 100 退出。恢复 `privileged=no` 后，容器内 `uid=0/euid=0`，Agent Web 与 Mihomo API/DNS 服务能够启动。因此安装器必须保持 `privileged=no`，不能为了 TUN 未验证的权限需求开启它。该设置只证明容器进程身份和基础服务启动，不证明 TUN 或 LAN 透明转发已经可用。

RouterOS 专用镜像使用 Mihomo gVisor TUN（设备名 `mihomo-tun`）。Agent 和主控会强制启用该 TUN，同时固定 `auto-route=false`、`auto-redirect=false`、`auto-detect-interface=false` 和 `strict-route=false`。这表示 Mihomo 只创建并接收 TUN 数据包，不自行修改容器路由或 RouterOS 路由。

**TUN 接口启动成功不等于 LAN 透明代理已完成。** LAN TCP/UDP/QUIC、DNS、回程路由、IPv6 和 Mihomo 故障时 fail-closed 必须分别验收。当前镜像配置变更不会自动接管 LAN 默认路由，也不会复制 Mihomo 分流规则到 RouterOS。未经实机验收，不要添加全 LAN 流量导入规则。

## 安装后检查

```routeros
/container/print detail where name="s5m-agent"
/log/print
/file print detail where name~"s5m-agent"
/container/config/print
```

检查容器是否显示 running 标志、镜像 tag 是否正确、数据挂载列表是否指向 `/data`。如需查看实时日志，可使用：

```routeros
/log/print follow
```

Agent Web 的容器地址为 `http://172.30.250.2/`。本脚本不发布 Mihomo API 端口；8088 仅在容器内部使用。

## 故障处理与安全边界

- 如果安装脚本仍在轮询，先让本次执行完成，不要重复导入。脚本用全局变量 `s5mAgentRouterOSInstallLock` 防止同一 RouterOS 用户并发执行；若脚本被强制中断且锁仍为 true，先确认没有安装任务正在运行，再执行 `:global s5mAgentRouterOSInstallLock false` 清除陈旧锁。不要在另一个安装任务运行时清锁。
- 若提示容器记录不存在或生命周期状态均为 0，执行 `/container/print detail` 与 `/log/print`，保留完整输出；不要先删除容器 root-dir、`s5m-agent/data`、tmp 或镜像层。
- 若出现下载/解压失败，检查 RouterOS DNS、默认路由、HTTPS 出站连通性、GHCR 可访问性及日志。容器出站还受现有 firewall filter forward 规则约束；脚本只创建源 NAT，不会擅自插入放宽转发策略的 filter accept 规则。请确认现有防火墙允许容器网段访问所需外网目标。不要通过关闭设备安全限制或放宽防火墙到全网来绕过问题。
- 若提示 `root-dir already exists`，先检查是否有容器引用该目录及其内容；不得递归删除。只有确认它是空的、未被任何容器使用的遗留目录后，才可由管理员单独处理。
- 每次安装为容器镜像 root-dir 生成独立随机目录名；失败时旧目录和部分镜像层会保留供诊断，但不会阻塞下一次尝试。长期失败可能留下未引用的镜像目录；清理前必须核实没有容器引用，且不得触碰 s5m-agent/data 持久化目录。
- 脚本失败时不执行自动回滚，不自动停止/删除容器、挂载、NAT、Bridge Port、VETH、网关地址或 Bridge；已创建资源、持久化目录及部分镜像数据保留供诊断。
- 不要在 issue、截图或聊天中暴露注册授权 Token、主控凭据或其他密钥。

## 相关官方文档

- [MikroTik RouterOS Container 手册](https://manual.mikrotik.com/docs/containers/)
- [MikroTik RouterOS Container CLI Reference](https://manual.mikrotik.com/docs/cli-reference/container/)


## RouterOS 实机验证：CIDR 检测自测

在正式导入安装器前，建议先在 RouterOS 7.25.3 设备上运行只读 CIDR 自测。该测试只执行 IP 地址与前缀计算，不创建接口、路由、NAT、容器或文件：

```routeros
/tool fetch url="https://raw.githubusercontent.com/Tony855/S5M-Master/dev/scripts/tests/routeros-cidr-selftest.rsc" dst-path=routeros-cidr-selftest.rsc
/import file-name=routeros-cidr-selftest.rsc
```

成功时必须看到：

```
PASS: all S5M-Agent RouterOS IPv4 CIDR overlap self-tests passed.
```

测试覆盖：/24 与 /16、/24 与 /25、/8 与 /16、相同网段、相邻网段、不同 /8、/24 外部主机及 /24 内部主机。任何报错都应停止安装，不要继续导入安装器。该自测通过只证明当前 RouterOS 解释器上的 CIDR 计算逻辑，不代表容器安装或 LAN 透明代理已通过验收。


### CIDR 重叠检测自测失败处理（2027-01-01）

RouterOS 7.25.3 x86 实机曾报告旧版自测中“/24 inside /16 must overlap”失败。旧实现依赖运行时构造的 `ip-prefix` 与 `in` 运算；本次改为纯 IPv4 掩码包含判断，避免该类型/解析路径。重新下载并运行更新后的只读自测，必须看到最终 PASS；失败时停止，不运行安装器。自测只验证 CIDR 计算，不修改路由器配置。


### 已有 Agent NAT 规则续装处理（2027-01-01）

重复运行安装器时，若发现 comment 为 `s5m-agent-routeros-nat` 的 NAT 规则，安装器会核验其 `chain=srcnat`、`action=masquerade` 和 `src-address` 是否与当前 Agent 子网完全一致；完全匹配时复用，不再重复创建。若同一所有权 comment 对应多条规则或参数不一致，安装器会停止并保留现场，不会删除或改写规则。不要为绕过预检而手动删除 NAT 规则。


## S5M-Agent RouterOS dev 单 VETH 安装器

开发版首次安装使用独立脚本 `scripts/install-s5m-agent-routeros-dev.rsc`，镜像固定为 `ghcr.io/tony855/s5m-agent-routeros:dev`。脚本自动创建专用 Bridge `s5m-agent-Lan`，并将除 WAN 接口（默认 `ether1`）以外的所有 Ethernet 接口自动加入该 Bridge；随后创建 `veth-s5m-lan` 并接入该 Bridge。Agent 地址为 `192.168.16.254/24`，默认网关为 RouterOS `192.168.16.1`，管理页面直接访问 `http://192.168.16.254:80/`。首次安装默认假设 `ether1` 是 WAN、其他 Ethernet 口都是 LAN；若物理接线不符合该约定，必须先修改安装器顶部的 `wanInterface`，不能盲目导入。安装器保留现有 `/s5m-agent/data`（若设备有内置 flash 则使用 `flash/s5m-agent/data`）并挂载到容器 `/data`；不创建管理网桥/第二张 VETH，不创建管理侧 NAT。PBR 将 Agent 自身源地址排除，避免出站流量被再次送回 Agent；仅允许 Agent 本机源地址出 WAN，并阻断其他 LAN 客户端直接出 WAN。IPv6 透明代理不在本脚本范围，IPv6 anti-bypass 仅作为防泄漏措施。完整卸载器同步清理该版本新增的 Agent WAN egress allow 规则及安装器创建的 LAN Ethernet Bridge Port/Bridge；若 Bridge 上残留非安装器拥有的端口，则保留 Bridge 并报告未完成清理。该安装器与 stable 安装器分离，不能用来替换正式版安装流程。

RouterOS Terminal 执行方式：

```routeros
/tool/fetch url="https://raw.githubusercontent.com/Tony855/S5M-Master/dev/scripts/install-s5m-agent-routeros-dev.rsc" dst-path=install-s5m-agent-routeros-dev.rsc
/import file-name=install-s5m-agent-routeros-dev.rsc
```

