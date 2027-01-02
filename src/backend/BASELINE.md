# 公共平台后端

来源为同级 Holo 提交 `[校验摘要]` 的九域平台。沿用其 go.mod、go.sum、平台身份与授权 Ent 定义、菜单消息及生成类型。仅引入当前依赖的通用部分，未拷贝环境文件、行业表、业务数据、密钥或部署配置。Google HTTP 注解来自 Kratos 2.9.2 的 third_party，保持来源声明。

在此目录执行 `pwsh -NoProfile -File scripts/generate.ps1 ent`。同一脚本支持 api、openapi、wire 和 ts。生成工具包括 Buf、protoc-gen-go、protoc-gen-go-http、protoc-gen-openapi、protoc-gen-typescript-http、Ent 与 Wire。TS 仅生成 HCM 目录，避免覆盖平台已有客户端。菜单消息保持参考提交的生成物，与本次 HCM 输入隔离。

运行 `go test ./...` 和 `go vet ./...`。数据库测试仅允许新建的本机隔离库，使用 `PLAT_TEST_DSN` 注入连接。禁止连接生产或旧工程数据库。

## 本机验收与复跑

后端启动时可设置 `PLAT_DB_MAX_OPEN_CONNS`，限制每个连接池的最大打开连接数。未设置或留空时取 30 与 PostgreSQL `max_connections` 三分之一向下取整后的较小值。显式设置须为正整数且不超过 `max_connections` 的三分之一，否则启动失败。修改后须重启进程，多个进程共用实例时按总量预留维护连接。

飞书登录默认关闭。要开启，六项 `PLAT_FEISHU_LOGIN=1`、`PLAT_FEISHU_APP_ID`、`PLAT_FEISHU_APP_SECRET`、`PLAT_FEISHU_TENANT_KEY`、`PLAT_FEISHU_TENANT_ID` 和 `PLAT_PUBLIC_URL` 必须齐全。缺任何一项，飞书接口全部拒绝，口令登录照常，启动日志写 `FEISHU_LOGIN_OFF` 和缺少的变量名。各项要求见[飞书登录接口第 1 节](../../docs/endpoints/modules/PLAT-203216-飞书登录.md#1-配置)。修改后须重启。

AI 接入默认关闭。设 `PLAT_AGENT_ACCESS=1` 并且库里有 `hcm_agent_token` 表才开启。缺表时只关掉这一项，启动日志写 `PLAT_AGENT_ACCESS_OFF reason=SCHEMA`。用法见[个人令牌接口](../../docs/endpoints/modules/PLAT-203216-个人令牌.md)。修改后须重启。

本轮使用 127.0.0.1 上独立的 PostgreSQL 17 实例。开发库 plat_dev 和自动化测试库 plat_test 隔离，数据库测试会创建独立模式。允许的数据库连接为 postgres 协议，主机限定 127.0.0.1。只支持默认连接参数或 sslmode=disable。btree_gist 扩展安装到 public，账号需要开发库对应的建表和扩展权限。

| 步骤 | 在项目内的操作 | 通过标准 |
| --- | --- | --- |
| 生成与编译 | 进入 src/backend，执行 `pwsh -NoProfile -File scripts/generate.ps1 all` 和 `go build -o <输出路径> ./app/admin/service/cmd/server` | 生成 Go、TypeScript、OpenAPI、Ent 和 Wire 产物。独立服务可编译 |
| 新库初始化 | 在获批的本机空白开发库，按下节注入配置，执行 `go run ./app/admin/service/cmd/server init-local` | 一个企业、四个受保护预设、首名管理成员、一个明确的管理账套和一条初始授权审计。启动服务时不重复执行 |
| 后端 | 注入 PLAT_DSN、VITE_AES_KEY，执行 `go run ./app/admin/service/cmd/server` | 仅监听本机 7788。未登录访问 `/admin/v1/me` 返回 401 |
| 前端 | 在 src/frontend/admin/vue-vben 单独设置与后端匹配的 VITE_AES_KEY，执行 `corepack pnpm install --frozen-lockfile` 和 `corepack pnpm dev:antd` | [本机登录](http://127.0.0.1:5666/#/auth/login) 可访问。浏览器通过同源代理访问后端 |
| 数据库回归 | 在后端设置 PLAT_TEST_DSN 指向独立测试库，执行 `go test -v -count=1 -mod=readonly ./...` 和 `go vet -mod=readonly ./...` | 确认 PostgreSQL 测试没有跳过。测试库可以重复运行，不能用开发库代替 |
| 页面回归 | 在前端分别执行 `corepack pnpm check:type`、`corepack pnpm lint`、`corepack pnpm test:unit`、`corepack pnpm build:antd` | 类型、规范、组件行为、打包分别通过 |
| 浏览器回归 | 在专门的本机验收环境启动前后端，给测试进程单独注入 PLAT_ADMIN、PLAT_PASSWORD，执行 `corepack pnpm exec playwright test e2e/plat-roles.spec.ts --workers=1 --browser=chromium` | 使用本机 Chrome，验证取消和完整角色生命周期。每执行一次会新增一个合成归档角色并保留审计记录 |

应用沿用平台登录字段。VITE_AES_KEY 为 16、24 或 32 字节的前端兼容配置，会出现在浏览器中。不要复用数据库凭据、服务密钥或测试账号口令。当前仅限本机合成数据。会话与未确认预览暂存在服务进程中。重启后需要重新登录和预览，已提交命令及审计记录保存在 PostgreSQL 中。

[接口交接与验证记录](../../docs/endpoints/modules/PLAT-api-and-sequence.md) · [后端任务](../../plans/905352/tasks/task-list.md) · [前端任务](../../plans/905373/tasks/task-list.md)

## 部署配置

下面四项都不设时，行为与本机开发相同，仅监听 `127.0.0.1:7788`，仅连接本机 `plat_dev`。四项都不是机密，填写有误时启动失败，日志不显示填写的内容。

| 变量 | 说明 |
| --- | --- |
| `PLAT_LISTEN_ADDR` | 监听地址，须为完整的 IP 和端口，例如 `0.0.0.0:7788`。不收主机名、端口 0 和多余空格。设置后不再读取 `PLAT_DIRECTORY_PORT`。只能用于目录、整合或账套模式 |
| `PLAT_TRUSTED_PROXY` | 代理自己的网段，逗号分隔，例如 `192.0.2.10/32`。对本机以外监听时必须设置 |
| `PLAT_DB_TARGET` | 部署库的主机、端口和库名，例如 `db:5432/hrm_trial`。须与 `PLAT_DSN` 中的写法逐字相同，不能登记 `plat_dev` 或 `plat_test` |
| `PLAT_DB_MARK` | 部署库的环境标记，例如 `trial`。须与 `PLAT_DB_TARGET` 同时设置，并与库内的 `plat.mark` 相同 |

下面两项限定收一个请求最多用多久，不设就用默认值。写法如 `10s`、`5m`。写错或超出范围时启动失败，不能关掉。

| 变量 | 默认 | 可填范围 | 说明 |
| --- | --- | --- | --- |
| `PLAT_READ_HEADER_TIMEOUT` | `10s` | `1s` 到 `1m` | 收完请求头的时限。到时直接断开，不写应答 |
| `PLAT_READ_BODY_TIMEOUT` | `5m` | `30s` 到 `30m` | 收完带照片或在职名单的请求的时限。到时返回 408 `REQUEST_TIMEOUT` 并断开，不开始办理，也不留暂存文件 |

- 5 分钟按单张照片上限算：原件最大 20 MB，编码后约 27 MB，每秒传约 93 KB 就能收完。10 MB 的照片每秒约 47 KB 就够。员工网络更慢时可以调大。
- 在职名单的检查和提交也会整份发来，文件最大 20 MB。一万行的名单约 1 MB。超过 64 KB 的名单一次只办一份，后来的最多排队 5 秒，再等不到就返回 429，所以几份大文件不会同时占内存。一份 20 MB 的名单办理时，进程内存约 420 MB，后端容器不能少于 768 MB。
- 其他请求的正文最大 64 KB，固定 30 秒内收完。页面平时把照片切成 40 KB 的小块逐块上传，每块都按这一条计时，不受照片大小影响。
- 只计收请求的时间。收完以后才开始算 10 秒的办理时限，所以传得慢不会占用办理时间。导入、导出和下载用多久都不受这两项影响。
- 两次请求之间空闲超过 3 分钟，连接也会断开。网关保留后端连接的时间要比 3 分钟短。

库内标记由数据库管理员设置一次：`ALTER DATABASE hrm_trial SET plat.mark = 'trial'`。

登记部署库后有两条限制。`init-local` 会被拒绝，建企业只用 `provision`。`PGHOSTADDR`、`PGSERVICE`、`PGOPTIONS` 有任何一项不为空都会拒绝连接，因为数据库驱动会用它们改写目标或伪造标记。

部署库从空库装起要两份签名许可，用 `permit` 准备。`inventory` 在部署机只读清点，`rehearse` 在本机测试库演练，`sign` 在保管私钥的电脑上签发，不连接数据库。先签装，再重新清点，签第二份。许可最长有效一小时，私钥不能放到服务器。

已经装完旧版 `0011`、还没有个人令牌表的库，`permit inventory` 照常清点，`permit sign` 会拒绝，并说明「库里是旧版的 0011 结构」。补表要停服务，并按升级另签一份许可。目前没有现成命令能签，只有自动测试走过这条路。

`/healthz` 表示进程能应答。`/readyz` 表示 2 秒内能连到数据库，否则返回 503。两个路径不要令牌，不写访问日志，只供部署内部探测，网关不要转发。

启动失败时，最后一行日志是 `PLAT_START_FAILED stage=代号`，只写代号，不写错误原文：

| 代号 | 先查什么 |
| --- | --- |
| `COMMAND` | 命令写错，登记部署库后用了 `init-local`，或运维命令没有办成 |
| `DB_TARGET` | `PLAT_DSN` 没有设置或写错，与 `PLAT_DB_TARGET` 不一致，两项登记没有同时设置，或存在 `PGHOSTADDR` 等变量 |
| `DB_CONNECT` | 连不上数据库，或者账号、口令、库名不对。具体是哪一种看数据库自己的日志 |
| `DB_MARK` | 库内的 `plat.mark` 与 `PLAT_DB_MARK` 不同 |
| `DB_POOL` | `PLAT_DB_MAX_OPEN_CONNS` 写错或超过上限 |
| `DB_SEED` | 连上了库，但权限点补不进去，多半是表还没有装好 |
| `DB_STALE` | 数据库比清除记录旧，像是启用了旧备份。日志里同时有 `PER_PURGE_STALE`。按下面「到期清除记录」再次清除后才能启动，不要绕过 |
| `CONFIG` | `VITE_AES_KEY` 没有设置或长度不对，或两项收请求的时限写错 |
| `MODE` | 目录、整合和账套三个开关互相矛盾 |
| `PROXY` | `PLAT_TRUSTED_PROXY` 写错 |
| `LISTEN` | `PLAT_LISTEN_ADDR` 写错，对外监听时没有设置 `PLAT_TRUSTED_PROXY`，或端口被占用 |
| `SERVER` | 其他服务错误 |

下面这些日志不影响启动，但说明有功能没有开：`PER_KEYS_REJECTED` 表示密钥文件不能用，证件等要加密的资料暂时不能办理。`CONFIG_FILE_MISSING` 后面写着变量名，表示这一项登记了业务资料文件，但文件不存在或打不开，用到它的页面会报错。暂时没有内容就放一份空清单 `[]`。`FEISHU_LOGIN_OFF` 表示飞书登录没有开。`PLAT_AGENT_ACCESS_OFF` 表示 AI 接入填了开启，但库里没有令牌表，或没能查到。

收到停止信号后，先等在办的请求，最多 12 秒，再等导出和导入，最多 10 秒。容器的停止等待至少设 30 秒，建议 45 秒。没等到时日志写 `PLAT_STOP_JOBS_PENDING`。重启后再查进度，导入和花名册导出会接着办，不用重新提交，但可能要等约 2 分钟才开始。

### 到期清除记录

没有设置 `PLAT_PER_PURGE_JOURNAL_DIR` 时，到期资料不会删除，一直显示待处理。启动日志写 `PER_PURGE_DISABLED` 和「到期清除没有启用」。设置并首次启用后，日志写 `PER_PURGE_ENABLED`。证件和银行卡的照片原件还要先登记「上传暂存清理」作业才会删除，登记办法见 `docs/endpoints/modules/PER-config-operations.md` 第七节。

| 变量 | 说明 |
| --- | --- |
| `PLAT_PER_PURGE_JOURNAL_DIR` | 清除记录目录的绝对路径。须事先建好，权限 700，归服务账号所有，不能是链接。不能与数据库或附件同卷，恢复备份时不能跟着退回 |
| `PLAT_PER_PURGE_JOURNAL_FIRST` | 只在首次启用的那一次命令里设为 `1`。不要写进长期配置 |
| `PLAT_PER_SIGN_KEY` | 核对清单签名的 Ed25519 公钥，Base64。服务器上只放公钥 |
| `PLAT_PER_RECOVERY_ISOLATED` | 恢复旧备份并停写以后，由人设为 `1`，声明没有其他程序连着这个库 |
| `PLAT_PER_RECOVERY_DRAFT` | 待签清单的绝对路径。导出时须是还不存在的文件 |
| `PLAT_PER_RECOVERY_FILE` | 已签清单的绝对路径。签名时须是还不存在的文件 |
| `PLAT_PER_SIGN_PRIVATE_FILE` | 签名私钥文件，PKCS#8 PEM，权限 600。只在离线机器上设置，不放服务器 |

| 命令 | 用途 |
| --- | --- |
| `per-purge-init` | 首次启用。给每家已登记密钥的企业各建一份记录。记录丢失时拒绝，不会重建 |
| `per-purge-check` | 核对记录和数据库，输出水位、行号和校验值，供保管人留底 |
| `per-purge-repair` | 只处理断电留下的半条。原字节另存一份后截掉。改动、缺号和丢失都不能这样修 |
| `per-purge-export` | 恢复旧备份后，对照记录写出待签清单。只有编号和版本 |
| `per-purge-sign` | 在离线机器上签名。机器上设置了数据库连接就拒绝 |
| `recover-personnel-purge` | 核对签名后逐件再次清除，再作废旧库里没有的未完成事件 |

启动时发现数据库比记录旧，服务拒绝启动，日志写 `PER_PURGE_STALE`。先做完恢复后的再次清除才能启动。记录读不出来或核不过时只停清除，其他业务照常，日志写 `PER_PURGE_UNAVAILABLE`。

## 本机首次管理范围

仅适用于获准的本机独立验收环境。先核对 `PLAT_DSN` 的目标为专用空白开发库。由操作人在受控环境提供下表各项，运行后从服务进程环境中移除一次性输入。真实口令、连接串和批准材料不得写入仓库。`PLAT_APPROVAL` 仅记录已核验的批准依据编号，程序无法替代企业的审批核验。

| 初始化输入 | 约束 |
| --- | --- |
| `PLAT_ADMIN`、`PLAT_PASSWORD` | 登录名无首尾空格，非空且最多 128 字节。独立测试口令 12 至 72 字节 |
| `PLAT_BOOK_CODE`、`PLAT_BOOK_NAME` | 企业确认的账套编号与展示名，分别最多 64 和 120 字符 |
| `PLAT_BOOK_ZONE` | 明确指定 IANA 时区，例如 `Asia/Shanghai`。不得使用主机的 `Local` |
| `PLAT_ADMIN_UNTIL` | 带时区偏移的未来 RFC3339 时刻。起点取本次初始化时刻，终点不含，不自动延长 |
| `PLAT_APPROVAL` | 非空审批凭据引用，最多 500 字符。不得填口令、身份证号或审批原文 |

结构准备完成后，企业、账号、成员、角色、账套、平台目录及关联、管理分配和范围、审计及授权版本在单个事务内提交。业务写入失败全部回滚，结构可保留。初始管理权限仅限基础平台，不派生员工资料、工资或审批权限。

**已有本机库**　旧账号仅有管理员角色关系时，接入新版本将保留受限登录，工作台显示“尚未分配管理范围”。请保留原数据和审计，不得用初始化覆盖原账号，也不得擅自把旧角色映射到新账套。旧角色的批量迁移仍需独立核准。确实无人可管且满足以下条件时，可对指定账套办理单次受控恢复。

## 本机受控恢复

正常增设、交接和撤销从「用户管理」办理。账套因管理期限届满等原因已无人可管时，运维先独立核实批准依据及受任人员。服务没有自助恢复接口。不得重跑初始化、修改历史授权或用测试样例代替企业核准。

在本机受控进程中设置环境变量。数据库连接和两份核准目录使用目标环境的现有配置。敏感值不要写入代码、工单或日志。

| 环境变量 | 核验内容 |
| --- | --- |
| `PLAT_DSN`、`PLAT_VERIFIED_PEOPLE_FILE`、`PLAT_SCOPE_CATALOG_FILE` | 目标库、核准人员和管理人登记。受任账号已经关联本人，两份目录在同一企业、账套中的人员键一致 |
| `PLAT_RECOVERY_TENANT_ID`、`PLAT_RECOVERY_BOOK_ID`、`PLAT_RECOVERY_USER_ID` | 企业、账套和受任账号的正整数编号。须为可登录的启用成员，无未结束或预约的冲突管理分配 |
| `PLAT_RECOVERY_PERSON_KEY`、`PLAT_RECOVERY_APPROVAL` | 核准人员键和本次新批准凭据引用，分别最多 64 和 500 字符。禁止复用原初始化或既往恢复批准，不填原文和口令 |
| `PLAT_RECOVERY_UNTIL`、`PLAT_RECOVERY_REQUEST_ID` | 带时区的未来 RFC3339 截止时刻，精度最多微秒。请求号为 1 至 128 个可打印非空格 ASCII 字符 |

在 `src/backend` 使用本机服务构建产物执行 `server.exe recover-admin`，也可用 `go run ./app/admin/service/cmd/server recover-admin`。命令执行完退出，不开启 HTTP 服务，不初始化库，不重设口令。账套仍有管理员、授权冲突、核准材料不全或等锁期间已过期，均应停止办理并复核。缺少合格的已关联候选人时没有强制放行选项。

结果不明时由同一操作人使用完全相同的请求号和参数重试。核对原请求与 `ADMIN_RECOVERED` 事件的追踪标识、操作者、账套、分配和截止时刻。让受任人重新登录，检查实际可管账套和期限。完成后从临时进程环境清除恢复参数。本机验收使用 `plat_test` 独立模式，未对用户测试账套执行恢复。
