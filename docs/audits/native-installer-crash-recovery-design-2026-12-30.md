# Native S5M-Server 安装器崩溃恢复设计（2026-12-30）

## 1. 审计基线与结论

- 审计仓库：`Tony855/S5M-Master`，分支 `main`。
- 审计基线：`d7d19d605bb1399d136a3aa133cba26cd36864cc`。
- 当前安装入口：`scripts/install-server.sh`；通过 `scripts/lib/installer-lock.sh` 使用 FD 9 + flock 串行化，再按顺序 source `00-preflight.sh`、`20-transaction.sh`、`30-runtime.sh`、`40-https.sh`、`50-finalize.sh`。
- 结论：当前机制具备同一 Bash 进程内的 ERR/INT/TERM/HUP 回滚，但不具备 SIGKILL、内核崩溃、断电或主机重启后的跨进程恢复能力。不能将现有 `rollback_install` 描述为崩溃恢复。

## 2. 已确认的事务边界缺陷

### 2.1 首个持久化应用备份之前已有系统变更

`00-preflight.sh` 在 `20-transaction.sh` 创建 `/var/backups/s5m-server-install-*` 之前就会：
- 复制旧环境文件到新路径；
- 在 `/tmp` 创建 `INSTALL_TMP_DIR`，PGDG 状态快照也位于该临时目录；
- 调整 PGDG keyring 读取权限；
- 在缺少基础工具时执行 APT 更新和依赖安装；
- 写入 PGDG keyring 与 `/etc/apt/sources.list.d/pgdg.sources`；
- 安装/升级系统包与固定 Go 工具链；
- enable/start PostgreSQL 17 main cluster；
- 读取既有数据库、角色、凭据和权限状态。

现有 EXIT trap 会在普通退出时恢复部分 PGDG/cluster/env 状态并删除临时目录；SIGKILL/断电不会运行 EXIT trap，且 `/tmp` 快照可能被清理。因此，只给 `20-transaction.sh` 增加日志并不能覆盖完整安装事务。

### 2.2 应用事务快照与运行时阶段

`20-transaction.sh` 在 PostgreSQL/系统依赖预检之后创建 `/var/backups` 下的备份目录，保存数据库 dump、账户/目录存在性标记、环境文件、二进制、systemd、Nginx、Certbot lineage/TLS 资产等。备份完成后才设置 `ROLLBACK_READY=1` 并注册错误/信号陷阱。

随后角色/数据库创建、用户和目录变更、环境文件写入、二进制替换、systemd 服务重启、Nginx/Certbot 配置等由多个阶段完成。备份目录路径主要保存在当前 Shell 变量 `BACKUP`；没有独立持久化事务索引供新进程定位。

### 2.3 提交标志只存在于进程内存

`50-finalize.sh` 在健康检查通过后设置 `S5M_INSTALL_COMMITTED=1`，但没有在持久化存储中写入原子 commit marker。进程在最后健康检查与 shell 退出之间被强制终止时，下一次运行无法区分“已成功但尚未退出”与“未完成事务”。

## 3. 目标设计：持久化双阶段事务日志

### 3.1 存储布局

采用 root-owned、0700 的持久化根目录：
`/var/lib/s5m-server-installer/transactions/<transaction-id>/`

每个事务至少包含：
- `journal.json`：schema_version、transaction_id、installer_version/source revision、created_at/updated_at、phase、status、backup_path、last_operation、recovery_attempts。
- `preflight/`：PGDG keyring/source、旧环境文件、PostgreSQL cluster 原始 enabled/active 状态及对应快照。
- `application/`：完整应用事务快照，包含 PostgreSQL dump 和现有 rollback 所需资源。
- `operations/`：需要跨进程核验的操作意图/结果标记；不保存明文数据库密码、Token、完整 DSN 或环境变量。
- `recovery/attempt-<n>.json`：每次恢复的开始、检查结果、阶段结果与失败原因。

写入要求：临时文件 + fsync + 原子 rename + 父目录 fsync；journal 与快照目录不得放在 `/tmp`。创建目录、写入快照和更新 phase 均先记录 intent，再执行动作，动作完成后再记录 result。恢复逻辑必须以系统实际状态复核，不能只相信阶段字符串。

### 3.2 状态机

```text
created
  -> preflight_snapshotting
  -> preflight_mutating
  -> application_snapshotting
  -> application_mutating
  -> verifying
  -> committed

任意非终态崩溃/异常 -> recovery_required
恢复开始 -> recovering
恢复完整 -> rolled_back
恢复无法安全判定/任一步失败 -> manual_intervention_required
```

终态只允许 `committed`、`rolled_back` 或 `manual_intervention_required`。只有健康检查通过、所有提交前验证通过、commit marker 原子持久化后，事务才算提交。不得通过清理 journal 或删除 backup 来推断提交。

### 3.3 启动门禁

- 安装器取得现有 flock 后，必须在任何 preflight 副作用前扫描事务目录。
- 当前进程对应的活动事务由其 transaction ID 识别；任何其他非终态事务均阻止启动新安装。
- 自动恢复仅在快照完整性、数据库身份、资源原始状态和所有恢复前置条件均可验证时执行。
- 状态未知、快照缺失/损坏、数据库名称冲突、服务无法停止、恢复操作结果不确定时 fail-closed，保留全部证据并输出事务 ID、备份路径和人工处理说明。
- 已提交或已完整回滚的事务可按保留策略归档；不能自动删除唯一备份。

## 4. 恢复策略与安全不变量

### 4.1 Preflight 恢复
- 将 PGDG keyring/source 与旧 env 的原始状态移入持久化快照。
- PostgreSQL cluster enabled/active 原状态必须记录并在恢复后核对。
- APT 安装的软件包与 Go 工具链属于系统依赖引导的单调副作用：不尝试自动卸载，避免误删原本被其他服务使用的依赖；恢复只回滚本安装器拥有的配置文件/服务状态。
- 若 APT/dpkg 处于未完成配置状态，恢复器不得并发执行 apt/dpkg；必须先检测并要求其完成或进入人工处理。

### 4.2 PostgreSQL
- 数据库 dump 必须先完成并通过 `pg_restore --list`，再允许进入会修改角色/数据库的阶段。
- 任何数据库 create/rename/allow_connections/terminate/drop 操作前，先持久化操作意图及固定的隔离数据库名；不能用重启后变化的 PID 重新计算名称。
- 恢复前查询数据库名、owner、allow_connections、活动连接、隔离数据库是否存在，并与快照和操作日志交叉核对。
- 不得仅因某个“created”标记缺失就 DROP 数据库；命令成功与标记写入之间存在崩溃窗口。无法证明数据库归属本事务时，保留数据库并转人工处理。
- 已存在数据库、角色密码、角色成员关系和数据库所有权不得被模糊恢复逻辑覆盖。

### 4.3 文件、服务与 TLS
- 对 env、binary、systemd、Nginx、Certbot lineage、deploy hook、ACL 等资源，恢复前必须确认快照完整且目标路径仍属于本事务预期。
- 先确认 S5M-Server 停止，再替换二进制/恢复数据库；服务状态未知时不执行破坏性恢复。
- Certbot timer 续期隔离继续保留；恢复阶段同样需要避免与 Certbot service 并发。
- Nginx 配置必须先通过 `nginx -t`，再恢复服务 enabled/active 状态。

## 5. 分阶段实施顺序

1. **Journal foundation**：实现安全目录、原子 journal、schema/version 校验、事务锁后启动门禁、状态迁移 API；先只做检测与 fail-closed，不声称自动恢复。
2. **Preflight durability**：把 PGDG/旧 env/cluster 快照从 `/tmp` 迁移至持久化事务目录；对每项 preflight 副作用增加 intent/result 与恢复验证。
3. **Application snapshot binding**：将现有 `BACKUP` 绑定到 transaction ID；备份清单、校验和、完成 marker 持久化；快照未完成前不允许任何应用角色/数据库修改。
4. **Idempotent recovery engine**：将当前 rollback 的资源恢复动作提取为可从新进程调用的恢复库；每个步骤都先 inspect，再 apply，再 verify；每步可重复运行。
5. **Commit protocol**：健康检查后原子写入 commit marker；恢复器只清理/归档已确认终态事务。
6. **Fault injection**：对每个 phase/action 的前后边界强制 SIGKILL；模拟重启后再次执行安装器；恢复两次；覆盖数据库 rename/create、文件原子替换、systemd、Nginx、Certbot、PGDG 和 cluster 状态。

## 6. 必须满足的测试矩阵

- 在 preflight 的每个系统变更前后 kill -9，验证新进程能发现事务且不覆盖现有资源。
- 在 dump 生成、dump 校验、应用快照完成 marker 前后 kill -9；不完整快照必须阻止自动回滚。
- 在 CREATE ROLE、CREATE DATABASE、GRANT、数据库连接禁用、连接终止、数据库 rename、二进制 install、env replace、systemd restart、Certbot certonly、Nginx reload 的命令成功与 journal result 写入之间分别 kill -9。
- 每个 crash case 重启恢复两次，第二次必须幂等；已恢复文件/数据库不能被重复破坏。
- 模拟备份缺失、校验和不匹配、数据库同名冲突、活动连接、服务状态 unknown、APT/dpkg lock、Certbot 正在续期、磁盘写满、fsync/rename 失败。
- 断言绝不删除无法证明归本事务所有的数据库、角色、证书或用户数据。
- 测试仅使用临时 PostgreSQL 17、fake systemctl/apt/certbot 与临时文件系统，不连接生产数据库，不操作真实主机。

## 7. 当前明确不支持的承诺

在上述阶段全部实现并通过故障注入 CI 前：
- 不宣称 SIGKILL/断电/重启后会自动恢复；
- 不宣称普通 ERR/EXIT 回滚等价于 crash recovery；
- 不允许发现未完成事务后直接重新运行安装并覆盖状态；
- 不自动卸载 APT 软件包或 Go 工具链；
- 不在缺少可靠快照或数据库身份不明确时尝试“尽力恢复”。


## 8. 第一阶段实现状态（批次 115，2026-12-30）

已实现：
- journal foundation，root-only 持久化目录与原子写入；
- 安装入口在 preflight 前创建事务身份；
- 安装阶段 phase 标记；
- committed / rolled_back / manual_intervention_required 状态；
- 未完成、损坏和人工介入事务的 fail-closed 启动门禁；
- journal 创建、更新、状态阻断与 terminal 放行的回归测试；
- finalize 独立 nounset 测试的 journal 依赖注入。

尚未实现：
- PGDG、旧 env、PostgreSQL cluster 原状态快照持久化；
- application BACKUP 与 transaction ID 绑定、备份完整性清单；
- PostgreSQL create/rename/connection-state 的持久化 intent/result；
- 新进程可调用的 rollback/recovery engine；
- 真正的 SIGKILL/重启后自动恢复测试。

因此当前版本只能可靠识别并阻止覆盖未完成事务，不能自动恢复。实施顺序仍按第 5 节推进，不得跳过快照迁移直接启用自动回滚。

## 9. 第二阶段实现状态（批次 116，2026-12-30）

已实现：
- preflight 根快照目录位于 transaction ID 下的持久化存储；
- 当前环境文件和 legacy 环境文件的原始文件/不存在状态快照；
- PostgreSQL 17 main cluster 原始 enabled/active 状态快照；
- PGDG keyring、source、keyring directory 元数据持久化快照；
- PGDG 快照文件和目录同步后才写入 preflight_snapshot_complete；
- 静态合同测试确保快照先于环境迁移和 PGDG 配置变更。

尚未实现：
- application BACKUP 与 transaction ID 绑定；
- PostgreSQL 数据库 dump 校验、rename/隔离库 intent/result 日志；
- 新进程可执行的 rollback/recovery engine；
- 真正的主机重启后自动恢复与全阶段 SIGKILL 故障注入。

当前仍然是证据持久化 + fail-closed gate，而不是自动恢复。APT 安装的软件包不自动卸载；任何状态不确定的事务继续阻止新安装。
