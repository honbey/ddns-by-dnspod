# 配置

配置分三类, 改动它们的途径不同, 排障时也按这个顺序找:

1. **静态配置**: 进程启动时读定, 改它需要重启. 载体是 YAML 文件 (或没有文件时的内置默认值) 加环境变量.
2. **运行时配置**: 存在数据库里, 在界面上改, 立即生效. 这类东西**不在配置文件里**, 配置文件里找不到它们是正常的.
3. **秘密**: 同样存在数据库里, 但字段级 AES-256-GCM 加密, 密钥是 `crypto.key_file` 指向的文件 (或 `DDNS_CRYPTO_KEY`).

## 静态配置段

全部 15 个段, 逐项含义见 [`config.example.yml`](../config.example.yml) 里的注释.

| 段 | 作用 | 关键项 |
| --- | --- | --- |
| `server` | 监听与日志 | `listen`, `mode`, `log_format`, `log_level`, `hsts`, `trusted_proxies` (仅 YAML), `reject_budget_per_minute` |
| `metrics` | Prometheus 端点 | `enabled` (默认关, 开了不带鉴权) |
| `database` | SQLite 文件 | `path` (WAL 模式, 单进程使用) |
| `backup` | 自动备份 | `enabled` (默认关), `schedule`, `dir`, `keep_daily`, `keep_monthly` |
| `history` | 变更历史保留 | `retention_days` (0 = 永久) |
| `oidc` | 资源服务器侧的令牌校验 | `issuer`, `client_id` 必填; `disabled` 仅限本地回环 |
| `frontend` | 运行时交给浏览器的参数 | 经 `/config.json` 下发, 改它不需要重新构建前端 |
| `crypto` | 主密钥位置 | `key_file`; 丢失它则已存凭证不可解密 |
| `dnspod` | 腾讯云 API | `endpoint`, `timeout` |
| `ipdetect` | 公网 IP 探测 | `timeout` (每来源), `defaults_file` (兜底池, 缺失不报错, 格式错误拒绝启动) |
| `scheduler` | 任务调度 | `enabled`, `fail_threshold` (连续失败几次才告警一次) |
| `cache` | DNSPod 读缓存 | `enabled`, `domains_sec`, `records_sec`, `lines_sec` |
| `api` | 对外 REST API 总开关 | `enabled` (关时外部调用 503, 已有 key 保留) |
| `acme` | 证书申请与续期 | 详见 [`certificates.md`](certificates.md) |
| `notifier` | 通知可达范围 | `allow_private` (默认拒绝私有/链路本地/元数据地址) |

默认的 `dnspod.endpoint` 为 `dnspod.tencentcloudapi.com`：该域名只有 CNAME，没有 AAAA 记录，SDK 调用走 IPv4。影响的是 API 的连接方式，与记录值无关，写 AAAA 记录不受影响；但纯 IPv6、无 IPv4 出口的主机无法访问这个端点。

## 运行时配置 (在数据库里)

| 内容 | 位置 | 界面入口 |
| --- | --- | --- |
| DNSPod 账号 | `accounts` | 账号页 |
| DDNS 任务 | `ddns_tasks` | 任务页 |
| 公网 IP 来源 | `ip_pool` | 设置 - IP 池 (可单独测试, 可排序) |
| 通知渠道 / 模板 | `notify_channels` / `notify_templates` | 设置 - 通知 |
| 默认通知绑定 | `settings[notify.defaults]` | 设置 - 通知 (没绑定自己的任务与证书走这里) |
| 投递记录 | `notification_log` | 设置 - 通知 |
| ACME 账号密钥 | `settings[acme.account]` | 随证书申请自动注册 |
| 证书 | `certificates` | 证书页 |
| API Key | `api_keys` | 设置 - API Key |
| 最近写库的二进制版本 | `settings[app.version]` | 无 (诊断用) |

## 秘密 (加密存储)

三处, 都受 `crypto.key_file` 保护:

| 内容 | 位置 |
| --- | --- |
| DNSPod 账号的 SecretKey | `accounts.secret_key` |
| ntfy 渠道密码 (若配置了) | `notify_channels.config` 的 `password` 字段 |
| ACME 账号私钥 (每个目录一份) | `settings[acme.account]` 各条目的 `key` 字段 |

密文格式 `v1.<密钥ID>.<base64>`, 密钥 ID 由密钥材料推导 (SHA-256 前 8 位 hex), 因此**同一把密钥无论来自文件还是 `DDNS_CRYPTO_KEY`, ID 恒定**. 密钥轮换与重加密见 [`database.md` 的密钥轮换一节](database.md#密钥轮换).

## 环境变量

### 通用规则

任意静态配置项都能用环境变量覆盖: `DDNS_` 前缀 + 配置路径大写, 点号变下划线.

| 环境变量 | 对应配置 |
| --- | --- |
| `DDNS_SERVER_LISTEN` | `server.listen` |
| `DDNS_SERVER_LOG_FORMAT` / `DDNS_SERVER_LOG_LEVEL` | `server.log_format` / `server.log_level` |
| `DDNS_SERVER_HSTS` | `server.hsts` |
| `DDNS_METRICS_ENABLED` | `metrics.enabled` |
| `DDNS_DATABASE_PATH` | `database.path` |
| `DDNS_BACKUP_ENABLED` / `DDNS_BACKUP_SCHEDULE` / ... | `backup.*` 全部五项 |
| `DDNS_CRYPTO_KEY_FILE` | `crypto.key_file` |
| `DDNS_CRYPTO_KEY` | 直接提供主密钥（base64），优先于 `crypto.key_file` |
| `DDNS_ACME_DIRECTORY` / `DDNS_ACME_OUTPUT_DIR` | `acme.directory` / `acme.output_dir` |
| `DDNS_SCHEDULER_FAIL_THRESHOLD` | `scheduler.fail_threshold` |
| `DDNS_NOTIFIER_ALLOW_PRIVATE` | `notifier.allow_private` |

列表型配置目前只有 `notifier.allow_private`：环境变量值按逗号或空白切分（两者都是分隔符）；
`server.trusted_proxies` 只能写在 YAML 里.

### 裸名变量

前端构建与服务端运行时共用同一批名字, 这 17 个不带 `DDNS_` 前缀:

| 环境变量 | 对应配置 |
| --- | --- |
| `AUTH_DISABLED` / `AUTH_DISABLED_SUB` | `oidc.disabled` / `oidc.disabled_sub` |
| `OIDC_ISSUER` / `OIDC_CLIENT_ID` | `oidc.issuer` / `oidc.client_id` |
| `OIDC_AUDIENCE` / `OIDC_SKIP_AUDIENCE_CHECK` | `oidc.audience` / `oidc.skip_audience_check` |
| `OIDC_JWKS_URL` / `OIDC_TIMEOUT_MS` | `oidc.jwks_url` / `oidc.timeout_ms` |
| `OIDC_USERNAME_CLAIM` / `OIDC_GROUPS_CLAIM` | `oidc.username_claim` / `oidc.groups_claim` |
| `APP_NAME` / `API_BASE_URL` | `frontend.app_name` / `frontend.api_base_url` |
| `OIDC_SCOPE` / `OIDC_REDIRECT_PATH` | `frontend.scope` / `frontend.redirect_path` |
| `OIDC_PROVIDER_NAME` / `OIDC_LOGOUT_URL` | `frontend.provider_name` / `frontend.logout_url_template` |
| `REPO_URL` | `frontend.repo_url` |

### 特殊变量

- **`DDNS_CRYPTO_KEY`**: 直接给出主密钥 (base64, 解出 32 字节), 优先于 `crypto.key_file`, 且是**单钥语义**: 设置它时密钥文件完全不读. 轮换时先取消它.
- **`DDNS_NOTIFIER_ALLOW_PRIVATE`**: CIDR 列表, 逗号分隔, 覆盖 `notifier.allow_private` 的默认拒绝.
- **首启导入变量** (下一节): `TENCENTCLOUD_SECRET_ID` / `TENCENTCLOUD_SECRET_KEY` / `NTFY_USER` / `NTFY_PASS` / `NTFY_SERVER` / `NTFY_TOPIC`.

## 首启导入 (provisioning)

进程启动时做一次性导入, **库里已有对应数据就跳过**, 所以这些变量只影响第一次启动:

1. 账号表为空且 `TENCENTCLOUD_SECRET_ID` / `TENCENTCLOUD_SECRET_KEY` 都设置: 导入一个名为 `env` 的账号.
2. 渠道表为空且 `NTFY_USER` / `NTFY_PASS` 至少设置一个: 建一个 ntfy 渠道, `NTFY_SERVER` (默认 `https://ntfy.sh`) 与 `NTFY_TOPIC` (默认 `ddns_by_dnspod`) 可覆盖.

之后以数据库为准; 想换凭证就在界面上改, 删掉变量也不会影响已导入的数据.

## 校验分级

**拒绝启动** (配置错了启动起来只会更糟):

- `oidc.issuer` / `oidc.client_id` 缺失 (校验开启时);
- `AUTH_DISABLED=true` 且监听地址不是回环;
- `backup.enabled` 为 true 且 `backup.schedule` 不是合法 cron;
- `ipdetect.defaults_file` 指向的文件存在但格式错误 (缺失不报错).

**只告警** (启动日志里回显, 自行判断): 其余全部检查, 如 `acme.key_mode` 属主不可读、`notifier.allow_private` 含 `0.0.0.0/0` 之类.
