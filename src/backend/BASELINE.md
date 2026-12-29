# 公共平台后端

来源为同级 Holo 提交 `[校验摘要]` 的九域平台。沿用其 go.mod、go.sum、平台身份与授权 Ent 定义、菜单消息及生成类型。仅引入当前依赖的通用部分，未拷贝环境文件、行业表、业务数据、密钥或部署配置。Google HTTP 注解来自 Kratos 2.9.2 的 third_party，保持来源声明。

在此目录执行 `pwsh -NoProfile -File scripts/generate.ps1 ent`。同一脚本支持 api、openapi、wire 和 ts。生成工具包括 Buf、protoc-gen-go、protoc-gen-go-http、protoc-gen-openapi、protoc-gen-typescript-http、Ent 与 Wire。TS 仅生成 HCM 目录，避免覆盖平台已有客户端。菜单消息保持参考提交的生成物，与本次 HCM 输入隔离。

运行 `go test ./...` 和 `go vet ./...`。数据库测试仅允许新建的本机隔离库，使用 `PLAT_TEST_DSN` 注入连接。禁止连接生产或旧工程数据库。

## 本机验收与复跑

后端启动时可设置 `PLAT_DB_MAX_OPEN_CONNS`，限制每个连接池的最大打开连接数。未设置或留空时取 30 与 PostgreSQL `max_connections` 三分之一向下取整后的较小值。显式设置须为正整数且不超过 `max_connections` 的三分之一，否则启动失败。修改后须重启进程，多个进程共用实例时按总量预留维护连接。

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
