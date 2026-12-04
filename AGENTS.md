# AGENTS.md

## Project Overview

DNSPod API 3.0 的解析管理 + DDNS。Go 后端为**无状态资源服务器**：无会话、无 Cookie、
无 trusted header，只验 `Authorization: Bearer`。
- 技术栈：Gin / GORM + 纯 Go SQLite / Viper / robfig/cron / 腾讯云 DNSPod SDK /
  golang-jwt；React 19 + Vite + Tailwind CSS v4 + shadcn-admin /
  TanStack Router + Query + Table / Recharts
- 前端是 OIDC public client（授权码 + PKCE），产物 `go:embed` 进单二进制

## Commands

```bash
make build            # = frontend + backend，产出 bin/ddns-server
make dev-frontend     # :5173，/api 代理到 8080
make dev-backend      # 后端 :8080
cd frontend && npm run typecheck && npm test
cd backend && go test ./...
make types            # 刷新 src/api-types.gen.ts（prebuild/pretypecheck 已自动跑）
cd backend && go test -run TestContract ./internal/api/   # 契约门禁
cd frontend && npm run test:e2e
cd backend && go test -tags=e2e ./e2e/ -v
./bin/ddns-server -c config.yml -backup backups/ddns-$(date +%F).db
./bin/ddns-server -c config.yml -rotate-key   # 密钥轮换: 新钥置为当前, 旧钥保留
./bin/ddns-server -c config.yml -rekey        # 存量密文全量刷到当前钥, 幂等
make version
```

改前端必须 `make build` 重编后端；改路由文件后先 `npx vite build` 重新生成 `routeTree.gen.ts`。

## General Rules

- **标点**：代码、注释与提交信息只用 ASCII 标点（`-`、`->`、`...`），禁用
  U+2014、U+2013、U+2192、U+2026。中文文档按中文标点习惯使用全角逗号、句号、冒号、省略号、括号等；本地化
  文案（`i18n/locales`）与 DNSPod 上游错误串不受代码规则约束。

## Development Platform

- **平台与仓库**：开发在 CNB 云开发环境进行；代码以 GitHub 为主仓库，CNB 仓库是其镜像。
  Issue 与 PR 一律在 GitHub 创建；创建后需在 CNB 对应仓库建一条 Issue 做追踪，并在其中用
  `#N` 标注 GitHub 侧的 Issue/PR 序号，以便从 CNB 指回源头（PR 同样处理）。

## Backend Rules

### API & HTTP

- **鉴权**：`/api/*` 走 `middleware.Bearer`（401 原因只进日志，带 request id）；
  `/api/v1/*` 是 CLI 的 API Key 接口，不走 Bearer；`/api/health` 开放；
  `authRequired=false`（后端 `AUTH_DISABLED=true`）时守卫放行
- **API Key 作用域**：密钥绑定一个账号（`key.AccountID` 覆盖 query 的 `account_id`）与一个域名，
  `model.APIKeyWildcard`（`*`）表示该账号全部域名；域检查只在 `model.APIKeyCovers` 实现
- **列表一律分页**（`page`/`page_size`，上限 `maxPageSize`），包括账号/证书/密钥/渠道；
  `lib/lists.ts` 的 `collectPages` 逐页读到全量（上限 `MAX_LIST_PAGES`），`mapBounded`
  是 Run All / Test All 的并发上限入口
- **响应**：成功 `{"data":...}`，失败 `{"error":"...","request_id":"..."}`，可带可选 `code`
  （枚举在 `openapi.yml`）。出口只有 `middleware.WriteJSON` / `WriteError` / `WriteCodedError`；
  内部错误只回通用文案，禁止返回 `err.Error()`
- **探针**：`/api/health` 存活、`/api/ready` 就绪（数据库 + IdP）。容器 healthcheck 是
  `ddns-server -healthcheck`（探 `/api/health`），地址从配置推导，环境变量优先；
  用 `-c` 改 `server.listen` 时探针仍探默认端口。`/metrics` 由 `metrics.enabled` 控制，默认关
- **契约**：`backend/openapi.yml` 是载荷形状的唯一来源，`src/api-types.gen.ts` 由它生成并入库
  （CI 校验漂移）；`contract_test.go` 双向比对路由表并校验响应

### Data & Storage

- **备份**：自动备份 `backup.enabled`（默认关），每次运行 `VACUUM INTO` 快照
  （`ddns-YYYYMMDD-HHMMSS.db`，0600）-> 对**快照**跑 `PRAGMA integrity_check`（不过删掉并记失败）
  -> 保留策略（近 N 天每天最新 1 份 + 近 M 月每月最早 1 份 + 最新一份永留）；启动先补跑一次
  保留；失败走默认通知绑定（owner_type 为 `backup`，无默认绑定时只有日志）。保留策略只动
  自己形状的文件。手动兜底 `-backup <path>`，与服务器同一份 `-c`；运行中拷 `ddns.db` 会丢
  WAL 写入。启用时 `backup.schedule` 非法拒绝启动
- **迁移**：`store/migrate.go` 是 gormigrate 版本化清单（`schema_migrations` 表），步骤单向、
  幂等（守卫条件决定做不做），目前只有 `0001_baseline`（11 模型 AutoMigrate），清单末尾是未来
  版本的扩展位；版本化之前的库不搬运数据，重建即可。加迁移 = 追加新 ID，不改已发布步骤；
  版本表出现本构建不认识的 ID 拒绝启动（`ValidateUnknownMigrations`）。`settings[app.version]`
  记最后写库的二进制版本（合法 semver 才记，`dev` 不记不拒），库比正式二进制新时拒绝启动
- **数据模型**：`DDNSTask` 声明 `Account` 关联，故 `account_id` 有外键；`Certificate` 不声明。
  删账号的引用检查在 `deleteAccount`（任务 + 证书），外键是兜底
- **两套历史**：`ddns_history` 按任务；`public_ip_history` 按主机（一行一个地址与其生效时刻，
  持续时间写在被替换的那一行，仍在用的地址没有持续时间）

### DDNS Execution

- **DDNS 执行**：按 `(账号, 域名, 地址族)` 分组，整组共享一次 IP 探测与记录列表，组内串行；
  以 DNSPod 真实记录为准，同主机同类型同线路只取第一条；探测源逐个尝试；失败只在首次写历史，
  SKIP 不写历史；通知按任务聚合（`buildRunMessage`，一个任务一条消息），整组结束统一发，
  同一任务的多渠道并行发送
- **IP 来源与默认池**：`ip_pool` 表是首选来源，按 `position` 排序（`POST /settings/ip-pool/reorder`
  一次重排）；某族没有启用的行时回落到 `ipdetect.defaults_file`（YAML，仓库根目录的
  `ip-pool-defaults.yml` 就是这份列表，直接编辑；镜像内置同路径），数据库永远优先于文件。每次真实探测
  回写 `last_success_at`/`last_error`/`fail_count`（默认池没有行，不记录）；`POST
  /settings/ip-pool/{id}/test` 手工探测一次并同样计入健康状态。有默认池覆盖某族时，
  「停用/删除最后一个源」的守卫放行
- **结果字段命名**：单主机的一次变更结果统一为 `host`/`result`（`ddns.Result`、`ddns_history`、
  `HistoryEntry`、`RunRecord`）；任务与证书的当前状态仍用 `last_status`。通知模板的
  `SubDomain`/`Status` 是对外字段名，为兼容既有模板保持不动
- **缓存**：`dnspod/cache.go` 泛型 TTL 缓存规避 429；`clientCache` 按账号复用，账号增删改时 `remove()`

### Notifications

- **通知路由**：任务/证书自己的绑定（owner 行上的 JSON 列）优先；没有绑定的走
  `settings` 表键 `notify.defaults`（默认绑定，模板可为 0 = 内置消息，事件在发送时判定）。
  每次发送尝试写 `notification_log`（SENT/FAIL/SKIPPED，渠道名做快照），与 history 同保留期；
  渠道的最近一次手工测试结果也存在行上（`last_test_at/last_test_status/last_test_error`）。
  `notify.Usage` 同时统计默认绑定，删渠道/模板（以及改模板事件）的 409 检查因此也覆盖它；
  两条发送路径共用 `notify.Deliver`（并发上限 4），DDNS 路径传入 30s 预算，超预算未发出的
  渠道写 SKIPPED 投递记录。**待办**：binding 仍是 JSON 列，反向查询
  靠全表扫描，计划迁回独立表（本次未做）

### Certificates

- **证书**：`internal/acme` 只做 DNS-01，TXT 记录复用 `internal/dnspod` 与所选账号；文件写
  `<acme.output_dir>/<子目录>/{cert,chain,fullchain,privkey}.pem`（certbot 命名，临时文件 + rename，
  私钥权限 `acme.key_mode` 默认 0600，链为空时删掉上一轮 `chain.pem`）；申请后台执行，
  `last_status`（RUNNING -> OK/FAIL）是 UI 唯一进度（接口 202）；ACME 账号密钥加密存
  `settings` 表键 `acme.account`（按 directory 分条）；删证书不碰磁盘；`/config.json` 下发
  `acmeEnabled`（= `acme.enabled`），前端据此隐藏入口，服务端 503 是唯一权威
- **证书并发与关停**：同时最多 `maxConcurrentIssuances`（2）张，排队时间算进该 run 的超时；
  关停顺序停调度器 -> 关 HTTP -> `Manager.Wait`（最多 10s）-> 关库；`inflight.Add` 必须在
  goroutine 启动前；`Start` 的 goroutine 带 recover；`notify` 的域名列表可能为空

### Config, Logging & Misc

- **配置**：默认值 -> YAML(`-c`) -> 环境变量（`DDNS_` + 大写路径）。每个 key 都要 `SetDefault`；
  公网地址来源不在配置里（`ip_pool` 表，`Settings -> IP pool` 维护），只有
  `ipdetect.defaults_file` 指向的兜底 YAML 例外（文件缺失不算错，格式错误拒绝启动）；
  `notifier.allow_private` 能用环境变量传列表；`DDNS_CRYPTO_KEY` 优先于 `crypto.key_file`；
  `Validate()` 只告警；拒绝启动的硬检查在加载路径上（OIDC 必填、非回环 `AUTH_DISABLED`、
  启用而非法的 `backup.schedule`、格式错误的 defaults 文件）。静态 / 运行时 / 秘密三类的完整
  划分与环境变量对照在 `docs/configuration.md`，schema 与备份 / 轮换流程在 `docs/database.md`
- **日志**：`log/slog` 写 stderr；`server.log_format`/`server.log_level` 可调；访问日志带 `rid`/`caller`
- **前端运行时配置**：SPA 的 `/config.json` 由服务端用 `oidc.*` + `frontend.*` + `acme.enabled`
  现算；`frontend/public/config.json` 只在非 Go 静态托管时有意义
- **语言**：`dnspod` 中匹配上游错误的中文串（SDK 默认 zh-CN，翻译即失效），线路名 `"默认"`

### Testing

- **测试夹具**：`internal/api` 的 `newTestServer` 用 `:memory:`；要重开库的测试自己给路径

## Frontend Rules

- **i18n**：`src/i18n/locales/zh.ts` 是源字典，`en.ts` 以 `typeof zh` 约束，缺键/多键是编译错误；
  新增文案先加 `zh.ts`。插值写 `{name}`，数量文案用 i18next 复数（`key`/`key_one`/`key_other`，
  传 `{ count }`）。组件用 `useTranslation()`，非 React 模块用 `i18n.t()`
- **列定义必须是 hook**：`useXxxColumns(actions)`，不能在 `useMemo` 里调工厂函数
- **zod schema 在组件内构造**（`xxxSchema(t)` + `z.infer<ReturnType<typeof xxxSchema>>`）
- **导航存 message key**：`sidebar-data.ts` 的 `titleKey` 在 `NavGroup` 里 `t()`
- **`i18n.test.ts` 的 ALLOWED**：只放输入示例与产品术语（`home`、`example.com`、`SecretId`）
- **分层**：`lib/http.ts` 是 HTTP 内核，不引入 i18n；错误文案在 `lib/describe-error.ts`；
  业务端点在 `features/<name>/api.ts`
- **错误态**：查询失败用 `components/error-state.tsx`（原因 + 重试），判定用 `isError`；
  已有数据时的刷新失败要保留屏幕内容
- **未配置账号提示**：`lib/query-client.ts` 按 `code: no_account` 判定，同一浏览器只 toast 一次；
  保存账号后 `clearMissingAccountNotice()` 复位。加 code 先改 `openapi.yml` 枚举
- **开放重定向**：`lib/redirect.ts` 的 `safeReturnPath` 是唯一判定；先剥控制字符，后判 `//`
- **跨标签页登出**：`lib/session-events.ts`；`signOut` 广播，`discardSession` 不广播
- **字体自托管**：`styles/fonts.css` 引 `@fontsource-variable/*`；加 CDN 链接会被 CSP 拦掉

## Security Rules

- 不要在 handler 里另写 `c.JSON` 拼错误体（见"响应"）
- `/metrics` 无鉴权：关闭时显式回 404 JSON，不能留给 SPA 兜底
- `server.trusted_proxies` 默认只有回环；反代在别的网段时显式加
- 安全头在 `middleware.SecureHeaders`（`frame-ancestors 'none'`、`object-src 'none'`、
  `font-src 'self'`），HSTS 由 `server.hsts` 控制，只在 TLS 终止于反代时开
- 凭证（SecretKey、ntfy 密码、ACME 密钥）AES-256-GCM 落库，密文格式 `v1.<keyId>.<base64>`，
  keyId = 密钥材料 SHA-256 前 8 位 hex（密钥来自文件还是 `DDNS_CRYPTO_KEY` 都恒定）；
  无 `v1.` 前缀的旧格式用环内各钥逐一尝试解。密钥文件是可容多钥的 JSON（v0 单行 base64
  首读原地升级，原子写）；轮换 = `-rotate-key` -> 起服务 -> `-rekey` -> 确认后可删旧钥；
  `-rekey` 遇解不开的值报错停止，不跳过。主密钥必须和库一起备份；响应只给 `key_hint`
- 通知渠道默认拒绝回环/链路本地/私有/组播，校验在真正建连时（`GuardURL` +
  自定义 `DialContext`）；放行内网只能用 `notifier.allow_private`，不可做成渠道级

## Project Decision-making

1. `autoCodeSplitting` 关闭（反代链对动态 chunk 返回 502）
2. 批量删除记录走 `POST /records/batch-delete`，不是 `DELETE /records/batch`
3. `/assets/` 可永久缓存，`index.html` 必须 `no-store`
4. `os.Exit` 跳过 defer：调度器启动失败时显式关库再退出，别用 `log.Fatalf`
