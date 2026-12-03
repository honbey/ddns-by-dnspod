# Changelog

格式参考 [Keep a Changelog](https://keepachangelog.com/)，版本号遵循 [SemVer](https://semver.org/lang/zh-CN/)。

**2.0.0 是 Go 重写**：单二进制交付，SPA 用 `go:embed` 打进进程。
v1.1.0 及更早版本是 Python 实现，变更记录以各自 tag 为准。

## [Unreleased]

### 新增

- DNSPod 记录分组现可在界面新建、重命名与删除；记录列表可按组筛选，选中记录后可批量移入目标分组或默认分组。
- 证书批量操作：列表可一次申请/续期多张证书，也可批量删除；签发中的证书会被跳过并提示数量。
- 登录页新增语言与主题切换，未登录时也能设定偏好。
- 定时备份：新增 `backup.enabled` / `backup.schedule` / `backup.dir`，按 cron 对数据库快照执行 `VACUUM INTO` 与 `integrity_check`，不通过则删除快照并记失败；保留近 N 天每天最新、近 M 月每月最早，最新一份永远保留，启动时补跑一次保留。备份失败走 `backup` owner 的默认通知绑定。
- 加密密钥版本化与轮换：密钥文件升级为可容多钥 JSON（v0 单行首读时原地升级），新增 `-rotate-key` / `-rekey` 两个运维标志；密文格式改为 `v1.<keyId>.<base64>`，接口只暴露 `key_hint`，`DDNS_CRYPTO_KEY` 优先于密钥文件。
- 通知默认绑定：`settings` 表键 `notify.defaults` 保存默认绑定，没有单独配置通知的任务或证书，
  变更与失败都发到这里；默认绑定的模板可留空（发送内置消息），事件在发送时判定。
- 投递记录：新表 `notification_log` 记录每次发送尝试（SENT / FAIL / SKIPPED，渠道名做快照并
  保留失败原因），保留期与历史一致；通知页新增「投递记录」标签。渠道的最近一次手工测试结果
  也写入行上（`last_test_at` / `last_test_status` / `last_test_error`）。
- 通知并行发送：同一任务或证书的多个渠道并发发送，一个慢渠道不再耗尽整轮的发送预算。
- IP 来源健康状态：`ip_pool` 新增 `position`、`timeout_sec`、`last_success_at`、`last_error`、
  `fail_count`。列表显示探测状态，来源可上下移动（`POST /settings/ip-pool/reorder`），也可
  单独测试一次（`POST /settings/ip-pool/{id}/test`，同样计入健康状态）。
- IP 默认池：`ipdetect.defaults_file` 指向一份 YAML，某地址族在数据库里没有启用的来源时回落到
  它，数据库始终优先。仓库根目录的 `ip-pool-defaults.yml` 就是这份列表，直接编辑即可（镜像内置
  同路径，无需复制）。有默认池覆盖某族时，允许清空该族的所有来源。
- 设置区：侧栏第三组改为可展开的「设置」二级菜单，含「通知」与「IP 地址池」；
  设置页改为普通页面布局，个人偏好仍留在 `/me`。
- 消息模板：`notify_templates` 保存消息正文（Go template），按 DDNS / 证书事件区分；
  任务与证书可为每个通知渠道绑定一个模板，并单独设置标题、tags 与自定义 header。
- 多主机 DDNS 任务：一个任务可管理同一域名下的多个主机（`@`、`www`、`git`...），共享账号、
  记录类型、线路、周期与通知设置；变更历史仍按主机记录。
- 渠道类型图标：ntfy 使用官方标识重绘的单色线性图标。
- `settings` 表：键值形式保存部署状态，现用于 ACME 账户密钥（`acme.account`，按 directory
  分条）。
- 证书检查周期：`Certificate` 新增 `renew_cron`（五段 cron，空表示只手动续期）与
  `renew_before_days`（到期前几天续期，0 表示用 `acme.renew_before_days`，上限 60）。
  调度器改为每分钟一次 tick，只处理表达式命中当分钟的证书；进程启动约一分钟后额外补查
  一次（不看表达式、只看剩余天数），避免按月的检查正好落在重启里。新建证书默认每月 1 号
  `acme.check_hour`。
- 记录分组接口：`group_id` 请求参数只按组查询（DNSPod 的记录列表不回报记录所属分组），
  新建记录可用 `RecordInput.group_id` 指定分组；换组走 `PATCH /api/domains/{domain}/records/group`，
  修改记录接口本身不带分组字段。
- 证书域名校验：新建或修改证书时，每个域名必须是该账号下的域名、其任意层级子域名，
  或二者的泛域名，否则返回 400 并指出是哪一个。国际域名按 punycode（ASCII 形式）比较
  与存储，输入 Unicode 形式会被转换，同一名字的两种写法按重复处理。DNSPod 无法返回域名
  列表时只记录告警，不阻断保存--签发时会再报一次，且那个错误更具体。
- 证书列表新增「通知」列，可直接开关 `notify_on_issue`；`/config.json` 新增
  `acmeDefaultRenewCron`，弹窗用它作为新证书的默认表达式，不再自带一份时刻。

### 界面

- 仪表盘的地址卡、统计卡、图表与最近变更改为统一节奏入场；地址使用等宽数字，状态点区分可用、未知与无 egress，失败数只在非零时提示。
- 移除仪表盘的任务健康卡片。
- 抽出共享空态、入场包裹与减少动态效果 hook；表格空态与加载骨架统一，行入场只在首次渲染发生，不随筛选、排序或刷新重播。
- 侧栏导航的激活态增加短过渡和指示条，卡片内距与分组间距收敛；去掉「General」分组标签，保持 shadcn-admin 风格不变。
- 侧栏分组只靠标题区分，去掉组间分割线；「设置」改为普通分组，凭证与 API 归入「访问」，可配置的项目仓库链接（`frontend.repo_url`，留空则不显示）归入「其他」。
- 「其他」组提供随包自带的 API 参考，由 `openapi.yml` 在构建时生成静态页，离线可用。
- 列表页改为固定视口高度：表头吸顶、表体独立滚动、分页器固定在底部；骨架与真实行占同一区域，页面级滚动条不再随行数变化。
- 表单统一为右侧抽屉：账号与 API Key 不再用居中弹窗；抽屉宽度、头部与滚动区一致，提交按钮按新建或编辑显示「添加」或「保存」。

### 变更（不兼容）

- 任务 `sub_domain` 改为 `hosts` 数组；批量创建接口 `POST /api/ddns/tasks/batch` 移除，
  一次创建的主机集合就是一条任务。旧表与旧列不再自动迁移，升级时必须重建数据库；
  唯一例外是 `certificates.auto_renew` 开关（表结构未变），启动时一次性消费。
- 版本化迁移与降级防护：数据库结构变更由 `schema_migrations` 表记录；遇到本构建不认识的迁移 ID，或 `settings[app.version]` 比当前二进制更新时拒绝启动，防止旧二进制写坏新库。
- `ddns_history.sub_domain`/`status` 改名为 `host`/`result`，`ip_pool.status` 改名为 `enabled`；
  `GET /api/history` 的筛选参数 `status` 改为 `result`（只有 OK / FAIL）。带旧列的库启动时会
  被拒绝，按重建处理。
- 通知渠道只保存端点与鉴权（ntfy 另有 topic、priority），事件订阅、模板、tags、headers
  移到绑定与模板；旧渠道的模板/tags/headers 不迁移，任务与证书需重新绑定后才会发送通知。
- 通知页从 `/notifications` 迁至 `/settings/notifications`，页内 tab（`#channels` / `#templates`）区分渠道与模板；`/settings/templates` 重定向到通知页的模板 tab。
- 通知渠道与模板删除时，"被引用"检查改为扫描任务与证书的 JSON 通知列表；`NotifyBindingView`
  不再带 `id`。
- `notify_bindings` 表删除：任务与证书的通知配置以 JSON 列 `notifications` 存在各自的行上，
  随 owner 一起增删。旧 `notify_bindings` 行不迁移，任务与证书需重新绑定通知。
- `acme_accounts` 表删除：账户密钥移入 `settings` 的 `acme.account`。旧表不迁移，升级后需重新申请证书。
- `public_ip_changes` 更名 `public_ip_history`：每行只存一个 IP 与其生效时刻，持续时间在被
  替换时写入该行；`/history/ip-changes` 与 `/stats/ip-changes` 的载荷改为
  `{family, ip, created_at, duration_sec}`（无 `old_ip`/`new_ip`）。旧行不迁移，IP 历史需重建。
- IP 地址池改 `ip_pool` 单表 CRUD（`GET/POST /api/settings/ip-pool`、`PUT/DELETE /{id}`），
  行含 name/url/family/path/enabled/comment；path 为点分字符串，`""` 表示取文本响应。
  配置文件 `ipdetect.v4/v6/v4_json/v6_json` 来源段删除，旧 `ipdetect.pool` 设置行也不再读取；
  来源需在界面上重建，之后只读数据库里的行。
  检测只走启用的来源，停用或删除最后一个可用来源会被拒绝，池为空时启动会告警。
  列表接口与其他列表一样分页（`page`/`page_size`）。
- 运行结果改为任务级：返回每台主机的记录数组，而不是单条结果。单主机字段为
  `host` / `result`，与历史记录一致；`/api/ip` 返回的 `family` 改为与请求参数同一套
  `v4` / `v6`（此前成功响应回传检测器的 `A` / `AAAA`）。
- 从 DNSPod 分组导入改为每个记录线路一条多主机任务，结果字段为 `created_hosts` /
  `skipped_hosts`。
- 新建记录未传 `ttl` 时默认 600（此前为 0，交给 DNSPod 的默认值）。
- cron 表达式的步长为 1（如 `*/1`）按通配符处理，与 `*` 等价。
- `Certificate.auto_renew` 移除，改用 `renew_cron`。升级时旧开关只消费一次：`auto_renew=1`
  的行补上默认表达式后清零，之后用户改回「手动」不会再被重新打开。请求里仍发送
  `auto_renew` 会返回 400 并提示改用 `renew_cron`。
- 证书列表不再显示服务端的输出目录：那是部署配置，`output_path` 仍在接口里。
- 签发中的证书不可删除：`DELETE /api/certificates/{id}` 对 `RUNNING` 证书返回 409；前端禁用单行删除，批量删除自动过滤并提示跳过数量，过滤后无可删项时给出提示。
- IP 来源创建（`POST /api/settings/ip-pool`）返回 201 而非 200；来源 URL 不再接受带凭据的
  写法（`user:pass@host`），凭据会随行入库并进入错误日志。
- 消息模板在被任务或证书绑定引用时不能改事件，返回 409（`template_in_use`）：改事件会让
  既有绑定永远静默跳过。
- `public_ip_history` 随 `history.retention_days` 清理旧行，仍在用的地址行（无持续时间）
  保留；此前只有 `ddns_history` 受保留期约束。

### 修复

- `/api/v1` 的 API Key 失败预算：与 Bearer 共用按来源 IP 的拒绝预算，缺 Key、无效 Key、禁用 Key 都计入，超预算直接返回 429 且不带 request id，按原因计入 metrics。此前 API Key 路径无预算。
- 批量删除失败反馈：账号、API Key、证书、通知渠道、任务五页统一计数；部分失败提示 `removedPartial`，全部失败回显首个失败原因，不再静默。
- 消除严格 CSP 下的违规报告：zod 首次解析会探测 `Function('')`，异常虽被吞掉，浏览器
  仍记为 `script-src` 违规。入口处 `z.config({ jitless: true })` 关掉 JIT，走非 JIT 解析。
- IP 探测失败的错误串不再携带上游响应体，避免非 IP 的响应内容进日志。
- IP 来源的"至少一个启用来源"守卫改为按地址族：有启用的 A / AAAA 任务时，v4 / v6 各自
  必须保留启用来源（改 family 计入移除）；整池仍至少保留一个启用来源。
- `RecordPublicIPHistory` 的旧地址收尾与新行写入放进同一事务。
- 运行通知的更新计数只算真正更新的记录（此前未变更的记录也计入）；一轮通知发送加 30s
  总预算；证书签发的通知改在并发名额释放后发送，慢渠道不再占住名额。
- 同一地址族的并发 IP 探测合并为一次：Run All 不再每个任务各探一遍公网地址。
- 证书签发 202 响应补上 `notifications` 字段，与列表、详情的形状一致。
- 通知发送跳过（渠道停用、模板事件不匹配）时记告警日志，不再静默丢弃。
- 新建 IP 来源时传 `enabled: false` 会被忽略并存成启用：`ip_pool.enabled` 的 GORM 默认值标签
  让零值不进 INSERT，DB 默认 `true` 生效。去掉该标签，由创建接口决定默认值。
- 状态徽章统一为一处映射：`SENT` / `OK` / `SKIP` / `SKIPPED` 与供应商的 `ENABLE` / `enable`
  都显示为同一套中文文案；各列表「状态」列的表头与筛选值统一为 `on` / `off`，记录与域名的
  状态不再原样显示英文枚举，任务开关从「暂停/恢复」改为「停用/启用」。
- 术语与文案统一：消息模板、默认绑定、归属对象；API Key 页不再混用「密钥」；渠道「最近测试」
  与运行状态共用 `StatusBadge`；消息模板提示不再写「通知模板」；运行消息的中文补齐句号；
  IP 池的文案键改为 `enabledLabel` / `enabledHint`；校验文案统一以句号收尾，删除重复的域名
  必填键，`certificates.nameRequired` 更名为 `nameInvalid`（它描述的是格式，不是必填）。
- 运行结果里的英文文案（`updated N host(s)`、`IP unchanged (...)`、`the channel is disabled`
  等）按固定短语在展示层本地化，上游（DNSPod / ACME）的原始报错仍原样保留；`/api/ip`
  失败响应不再返回英文 `message`。
- `/api/ip` 补 `PublicIP` 契约 schema；JSON 列（hosts、header、通知绑定）共用同一套
  编解码实现。
- 列表表格共用同一个 `DataTableShell`：表头排序语义、加载骨架、空态与分页插槽只有一处
  实现，各表的加载高度和空态样式不再逐页漂移。

## [2.1.0] - 2026-11-10

### 新增

- DNSPod 域名分组：`GET /api/domain-groups` 按账号列出分组，`Domain` 带回
  `group_id`，域名页新增分组列与分组筛选。域名分组与单域名内的记录分组互不混淆。
- DDNS 任务批量创建：`POST /api/ddns/tasks/batch` 一次事务创建多个子域名并返回
  `created` / `skipped` / `task_ids`，只重建一次调度。任务弹窗支持空格或英文逗号
  分隔多个子域名，编辑模式仍是单值。
- 任务去重：`(账号, 域名, 子域名, 记录类型, 线路)` 判定同一任务，调度表达式不参与；
  新建、编辑、分组导入与批量创建共用一套判定。单条冲突返回带 `duplicate_task`
  码的 409 并按码翻译，批量与导入跳过已存在的主机。
- 主题在首帧就位：`public/theme-init.js` 在模块启动前确定配色，消除深色用户的白闪；
  `:root` 与 `.dark` 声明 `color-scheme`，原生滚动条、日期控件与自动填充一起切换；
  `theme-color` 由 `ThemeProvider` 维护并与 `--background` 对齐。
- 主题偏好契约：`lib/theme.ts` 收拢枚举、默认值、存储键与 `parseTheme`，首帧脚本
  保留等价白名单。存储降级按写探测与 `lib/storage.ts` 对齐，`Toaster` 改用
  `resolvedTheme`。
- 按时段招呼语：Dashboard 副标题在本地 05/12/18/23 点切换中英文案，按整点重排
  定时器并在标签页恢复可见时校准；`msUntilNextHour` 覆盖 DST 与时钟回拨。
- 主题切换动画：太阳与月亮旋转 180 度并淡入淡出，`prefers-reduced-motion` 下关闭。
- 手绘线性图标（证书、域名、账号、语言、IPv4、IPv6）接入侧栏、个人资料下拉与
  仪表盘；证书印章改为五角星。toast 新增 success / warning / info 配色令牌。
- i18n 覆盖测试与设置菜单重排，语言与主题可跟随系统，偏好存储按可用性三级降级。

### 变更

- 版本号从 `2.0.1` 升到 `2.1.0`；`backend/openapi.yml` 的 `info.version` 仍是唯一
  来源，`frontend/package.json` 与 `package-lock.json` 同步，CI 继续校验三者一致。
- 契约收紧：`BatchTaskInput.sub_domains` 声明 `minItems: 1` / `maxItems: 100`，三个
  任务输入的 `record_type` 限定为 `A` / `AAAA`，`api-types.gen.ts` 随契约重新生成。
- 分组导入改用请求体的 `account_id`；API Key 调用仍钉在密钥所属账号。
- 分页器重做为页码输入，侧栏分区改名 General，品牌标与 favicon 改为手绘 D，
  个人资料页与 Dashboard 空态重新排版。
- Playwright 升到 `1.65.0`；ESLint 只对首屏脚本声明浏览器全局，node globals
  不再泄漏到该文件；测试补上 DST 回归、上限漂移与 afterEach 隔离。

### 修复

- 登录跳转不再产生嵌套重定向。
- `displayName` 遇到空 claim 继续往下找，招呼语不会再缺名字。
- 非法的主题存储值与空串统一降级为 `system`，避免空类名触发
  `classList.add('')` 异常，也避免首帧与挂载后配色不一致。
- `theme-color` 不再残留与背景不符的旧色值；时钟回拨时定时器不再以 1ms 空转。

## [2.0.1] - 2026-11-09

### 新增

- `.github/workflows/release.yml`：标签推送或手动触发时，用 workflow 自带的
  `GITHUB_TOKEN` 构建镜像并推送到 `ghcr.io/honbey/ddns-by-dnspod`（版本 tag 与 `latest`），
  再按本段内容创建 GitHub Release。`ci.yml` 仍只做构建验证，不推送镜像。

### 变更

- 版本号从 `2.0.0` 升到 `2.0.1`。`backend/openapi.yml` 的 `info.version` 仍是唯一来源，
  `frontend/package.json` 与 `frontend/package-lock.json` 同步；`-version`、`/api/health`
  与镜像 tag 都由此推导。

## [2.0.0] - 2026-11-09

Go 重写。

### 新增

- 域名解析管理：记录增删改查、批量新增/删除、启用暂停、线路选择，可替代 DNSPod 控制台
- DDNS 任务：调度器按 `(账号, 域名, 地址族)` 分组执行，整组共享一次 IP 探测与记录列表
- 变更历史：按任务与按主机两套，公网地址存活时长可视化
- 证书：Let's Encrypt DNS-01 签发与自动续期，走已有 DNSPod 账号，无需对外开端口
- 通知：ntfy 与通用 webhook，支持自定义模板与请求头。一次运行只发一条消息--同一主机的多条
  记录合并成一条（含 `records` 列表，模板里可 range `Records`）；单条记录时标题与正文与旧版一字不差
- API Key：供脚本调用的对外 REST API（`/api/v1`），作用域限定到账号 + 域名
- OIDC 登录（授权码 + PKCE），界面中英双语
- 探针 `/api/health`、`/api/ready`，指标 `/metrics`（Prometheus，`metrics.enabled` 默认关）
- `-backup` 一致性快照（`VACUUM INTO`），同名可重复执行，产物 0600
- OpenAPI 契约（`backend/openapi.yml`）作为载荷形状的唯一来源，前端类型由它生成，
  契约测试与镜像构建都会校验实现没有漂移
- `oidc.opaque_tokens`：opaque token 的 userinfo 回退，默认关闭。只在 issuer 按客户端隔离
  userinfo 时打开，否则 audience 校验无处落地。
- Go 端到端测试（`backend/e2e/`，`-tags=e2e`）：真二进制 + 临时库，覆盖嵌入的 SPA、两个探针、
  `/config.json`、未知 `/api` 路径的 JSON 404、`/metrics` 关闭时的 JSON 404、验签预算 429。
  `make test-e2e` 与 CI 都会跑。
- 验签拒绝预算：`server.reject_budget_per_minute`（默认 30）。同一来源每分钟失败超过该值
  返回 429；只计失败，有效 opaque token 不受影响。
- Playwright 端到端：`npm run test:e2e` / `make test-e2e`，由 `e2e/server.sh` 起真二进制与本地 IdP。
- `.editorconfig`、`.npmrc`、`.github/renovate.json`、`.env.example`。
- 变更历史页改为 Tabs：任务历史与 IP 历史共用一页。IP 历史分页浏览，支持 CSV 导入
  （`time,ip[,family]`，无偏移时间按 UTC 解析），坏行按行号报告，重复地址不产生新行。
- `GET /api/history/ip-changes`（分页）与 `POST /api/history/ip-changes/import`（multipart）；
  导入把样本按时间并入解析时间轴，既有行不被删除。
- Playwright 用例覆盖历史页的 tab 切换与 CSV 导入。

### 变更

- OIDC 的 discovery、JWKS 与 userinfo 请求逐跳校验可信 URL 并限制重定向次数；`jwks_uri` 与
  `userinfo_endpoint` 同样要求 https 或 loopback。
- opaque token 的 userinfo 结果增加短期正/负缓存与全局/按来源并发门；未知 token 超额后
  每 5 秒最多探测一次。
- 前端登录回调和 provider metadata 查询都加时限；登出在 provider 失败或超时时仍清除本地状态。
- 本地 IdP 统一为 `frontend/e2e/mock-idp.mjs`（RS256 JWT，无依赖），替换 `e2e/idp.mjs`。
- issuer 既不是 https 也不在 loopback 时被永久拒绝（`configErr`）。
- 环境变量设为空值表示清空列表，例如 `DDNS_NOTIFIER_ALLOW_PRIVATE=""`。
- `/config.json` 的拉取与登出时的令牌撤销都限时。
- e2e 的本地 IdP 显式开启 `DDNS_OIDC_OPAQUE_TOKENS`，生产保持默认关闭。
- 历史页的域名筛选改用共享的空数组，`useMemo` 才能命中。
- 版本号只写一处：`backend/openapi.yml` 的 `info.version`，经 `-ldflags -X` 打进二进制，
  由 `-version` 与 `/api/health` 对外；CI 校验 `frontend/package.json` 一致。
- i18n 源字典改为中文：`zh.ts` 是源，`en.ts` 以 `typeof zh` 约束；`MessageKey` 与
  `i18next.d.ts` 从 `zh` 推导。
- 新增 ESLint（flat config）与 Prettier，进 CI；生成物不参与格式化。
- i18n 字典覆盖测试：引用键必须存在、字典里没有死键；删掉 13 个未引用的键。
- 删除 `frontend/e2e/auth-e2e.mjs` 与 `make e2e-auth`，登录流程由 Playwright 覆盖。
- 源码与文档里的 Unicode 标点换成 ASCII，本地化文案与 DNSPod 上游错误串除外。
- 清理 `web-app-fs` 残留与 `vite.config.ts` 的陈旧 session cookie 注释。
- `backend/internal/frontend/dist` 整目录忽略，只留 `.gitkeep`；未构建时 SPA 回落 503 JSON。
- `src/api-types.gen.ts` 入库，CI 重新生成后比对 `git diff`。
- `make backend` 依赖 `frontend`，`make -j` 不会嵌入旧的 dist。
- `/metrics` 关闭时返回显式 JSON 404。
- 依赖改为精确版本；`@playwright/test` 取代裸 `playwright`。
- 镜像运行层改为 `scratch`：静态二进制 + CA 证书 + `/data` `/certs` `/tmp`，180 MB -> 49 MB；
  tzdata 由 `time/tzdata` 编进二进制。
- 容器 healthcheck 改为 `ddns-server -healthcheck`（exec 形式，探 `/api/health`），不再需要 wget。
- compose 使用项目默认网络，8080 发布到宿主回环（`DDNS_PORT` 可改）；README 部署改为复制
  `.env.example`，腾讯云凭证可留空、登录后在界面添加。
- 错误响应新增可选 `code`（目前只有 `no_account`）。未配置账号时的失败提示按 code 判定，
  同一浏览器只弹一次，保存账号后复位。
- `/api/stats/ip-changes` 的 `family` 从带 `default: v4` 的 `Family` 换为无默认值的
  `FamilyFilter`，与服务器空值表示两个地址族的既有行为一致；非法值由 200 空列表改为 400，
  两个历史 GET 的 `400` 已补进契约。
- 导入结果的 `IPHistoryImportError` 新增 required 枚举 `code`（`time_invalid`、`time_future`、
  `time_too_old`、`ip_invalid`、`family_invalid`、`family_mismatch`、`row_invalid`、
  `duplicate_row`），前端按 code 翻译；`message` 只作日志。
- CSV 导入识别 UTF-8 BOM（Excel 导出的表头），请求体超过上限时说明大小限制，
  不再误报缺少 file 字段。

### 安全

- 凭证（SecretKey、通知密码）AES-256-GCM 落盘，主密钥 0600；接口只返回 `key_hint`
- `AUTH_DISABLED` 只允许 loopback 监听，否则拒绝启动
- 响应头含 CSP（`frame-ancestors 'none'`、`object-src 'none'`）、Permissions-Policy、COOP/CORP；
  HSTS 由 `server.hsts` 控制，只在 TLS 终止于反代时开
- `server.trusted_proxies` 默认只信任回环，加宽需显式配置
- 通知渠道默认拒绝回环/链路本地/私有/组播地址，校验发生在真正建连时
- API Key 只存哈希，明文仅创建时返回一次
