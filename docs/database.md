# 数据库

单文件 SQLite, 路径 `database.path` (默认 `data/ddns.db`), WAL 模式, 单进程使用.
**运行中直接拷贝该文件会丢未 checkpoint 的事务**, 备份一律走本文的流程.

## Schema 总览

| 表 | 内容 |
| --- | --- |
| `accounts` | DNSPod 账号; `secret_key` 加密存储 |
| `ddns_tasks` | DDNS 任务 (域名, hosts, 类型, 线路, cron) |
| `ddns_history` | 每次变更一行; 保留期 `history.retention_days` |
| `public_ip_history` | 公网 IP 变更与存活时长 (统计图表的数据源) |
| `notify_channels` | 通知渠道; ntfy 的密码在 `config` JSON 内, 加密存储 |
| `notify_templates` | 通知模板 |
| `notification_log` | 每次投递一行 (含失败原因); 与历史同保留期 |
| `ip_pool` | 公网 IP 来源 (顺序, 健康字段) |
| `api_keys` | 对外 API Key |
| `certificates` | 证书 (域名, 输出目录, 检查周期, 状态) |
| `settings` | KV 表, 存 `acme.account` / `notify.defaults` / `app.version` |
| `schema_migrations` | 迁移版本表 (gormigrate 维护) |

## 迁移约定

Schema 变更是**版本化**的: 每个步骤在 [`store/migrate.go`](../backend/internal/store/migrate.go)
的清单里有一个 ID (形如 `0004_public_ip_changes_to_history`), 应用一次, 把 ID 记进
`schema_migrations`, 之后任何启动都不再执行. 步骤是**单向**的, 没有回滚函数;
撤销一个已发布的步骤 = 写一个新步骤.

现行版本清单:

| ID | 内容 |
| --- | --- |
| `0001_baseline` | 当前完整 schema (AutoMigrate 11 个模型) |
| `0002_task_sub_domain_to_hosts` | 旧 `sub_domain` 列的数据移入 `hosts` 并删列 |
| `0003_ip_pool_to_ip_sources` | `settings[ipdetect.pool]` 移入 `ip_pool` |
| `0004_public_ip_changes_to_history` | 旧 `public_ip_changes` 表移入 `public_ip_history` |
| `0005_notify_bindings_to_json` | 旧 `notify_bindings` 表移入 JSON 绑定 |
| `0006_acme_accounts_to_settings` | 旧 `acme_accounts` 表移入 `settings[acme.account]` |

**加一个新迁移**:

1. 在 `schemaMigrations` 清单末尾追加一条, ID 用下一个四位序号 + 下划线描述.
2. 步骤必须**幂等**: 守卫条件 (表/列/键是否存在) 决定做不做, 崩溃在步骤与记录之间时重跑不破坏已做的一半.
3. 不改任何已发布步骤; 已应用的步骤在旧库上重放必须仍是 no-op.
4. 测试: 用临时文件库先造出"旧形状", 清空 `schema_migrations`, 重新 `New`, 断言数据搬走且旧形状消失. 现有迁移测试就是这个模式.

两道配套保护:

- **版本表里有本构建不认识的 ID** 时拒绝启动 (`ValidateUnknownMigrations`): 回退代码后库比代码新, 与其悄悄写坏不如大声失败.
- **`settings[app.version]`**: 每次启动记下写库的二进制版本 (合法 semver 才记, `dev` 不记); 库的版本比当前二进制新且当前是正式版时拒绝启动, 提示升级二进制或恢复旧备份.

## 备份与恢复

### 自动备份

`backup.*` 配置段 (默认**关**):

| 项 | 默认 | 含义 |
| --- | --- | --- |
| `backup.enabled` | `false` | 总开关 |
| `backup.schedule` | `0 3 * * *` | 五段 cron, 服务器本地时间 |
| `backup.dir` | `backups` | 快照目录 |
| `backup.keep_daily` | `7` | 近 N 天每天留最新一份 |
| `backup.keep_monthly` | `6` | 近 N 个月每月留最早一份 |

每次运行: `VACUUM INTO` 快照 (文件名 `ddns-YYYYMMDD-HHMMSS.db`, 权限 0600) ->
对**快照文件**跑 `PRAGMA integrity_check`, 不过就删掉这份坏快照并按失败处理 ->
应用保留策略. **最新的快照无论多旧都保留** (它是仅有的副本). 启动时先补跑一次
保留策略, 停机超过保留窗口的部署起来时目录就是干净的. 失败会走默认通知绑定
(没配置默认绑定时只有错误日志), 投递记录里 owner_type 为 `backup`.

保留策略只动自己写的文件: 目录里任何不是 `ddns-YYYYMMDD-HHMMSS.db` 形状 (或日期不合法)
的文件一律不碰.

### 手动备份

```bash
./bin/ddns-server -c config.yml -backup backups/ddns-$(date +%F).db
```

与服务器**同一份 `-c`** (要指向同一个 `database.path`). 备份连接不触发迁移,
也不会写库.

### 恢复

1. 停进程.
2. 用快照覆盖 `database.path`.
3. **`crypto.key_file` 指向的密钥文件必须和库来自同一份备份**: 密钥丢了,
   库里的账号凭证, ntfy 密码与 ACME 密钥都不可恢复.
4. 起进程, 看 `/api/ready`.

库比二进制新 (版本号更大) 时进程会拒绝启动, 这是预期行为: 先升级二进制,
或恢复更旧的备份.

## 密钥轮换

密文带密钥 ID (`v1.<id>.<base64>`), 密钥文件是可容纳多把密钥的 JSON
(`{"format":"v1","current":"<id>","keys":{...}}`), 旧的单行 base64 文件首次读取时
原地升级. 轮换流程:

```bash
# 1. 停服务
# 2. 生成新密钥并置为当前 (旧密钥保留在文件里, 一切照常可解)
./bin/ddns-server -c config.yml -rotate-key
# 3. 起服务 (新数据用新密钥写)
# 4. 把全部存量密文刷到当前密钥
./bin/ddns-server -c config.yml -rekey
# 5. (可选) 确认无事故后, 从密钥文件里删掉旧密钥的条目, 再起服务验证
```

`-rekey` 幂等: 已在当前密钥下的值只验证不重写. 它遇到任何一把密钥都解不开的值会
**报错并停止**, 不会跳过 (跳过等于宣告失败的同时留下一份不可恢复的秘密).

两条单向门, 升级后无法用旧二进制打开:

- 密钥文件升级成 v1 JSON 后, 旧二进制按 base64 读会失败;
- 刷成 `v1.<id>.` 前缀的密文, 旧二进制按裸 base64 解会失败.

`DDNS_CRYPTO_KEY` 是单钥语义且遮蔽密钥文件: 轮换前必须先取消它
(`-rotate-key` 检测到会拒绝执行).
