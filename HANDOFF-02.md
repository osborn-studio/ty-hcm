> [项目移交总索引](HANDOFF.md) · [104900 计划](plans/104900-20261223-plan.md) · [5 张前端卡](plans/104900/tasks/task-list.md) · [418255 计划](plans/418255-20261223-plan.md) · [4 张后端卡](plans/418255/tasks/task-list.md) · [详情设计及缺口](plans/104900/0004-详情设计汇编.md)

[听力筛查技术底座 · 两版源码和复用对照](references/hearing-screening/README.md)
> 下列数量和核验结论指原源码快照。新增的 [全部 PRD](docs/handoff/PRD.md) 和 [本地来源对照](docs/handoff/全部资料.md) 单独列示。本次只补文档，未恢复开发、测试或签收。

# 02 员工与任职源码移交

截至 2026-12-23 停工时的整项目快照。基于公开主线 `9e4c1d55`，包含 01 组织与权限。接收人可直接解压完整 ZIP，从本文件定位入口。此次只核对交付文件和来源，未运行构建、业务测试或验收。

## 接收时先看三处缺口

1. 前端 104900 已收花名册列表、面板、筛选、会话处理及测试。0004 独立详情与返回仅有卡内需求和测试设计，未收到独立视觉稿、原型或 `views/app/personnel/detail/index.vue` 及相应测试。不能据此确认详情或返回可用。
2. 后端 418255 已保留目录授权、能力应答、路由与停工时的验收测试源码。0004 实际服务联验尚未收口。服务端要求菜单及能力请求声明 `X-Hcm-Personnel-Entry: 1`，本次收到的前端源码未找到该请求头。前端会检查花名册与隐藏详情是否成对出现，菜单及页面联通仍待接收方核实。
3. 已补交 [0023 HTTP 公开回执](plans/126275/验收/0023-http.json)、[来源与摘要](plans/126275/验收/公开说明.md) 和 [126275 收尾任务清单](plans/126275/tasks/task-list.md)。公开回执与原件结构化内容等值。本次未重跑相关用例。未附运行日志、样本、登录配置和构建物。项目内的计划和历史检查记录以各自版本为限。

## 包含的文件

| 范围 | 目录与来源 |
| --- | --- |
| 服务端 | [Go 工程](src/backend/)，126275 的 ec1bdbd、B1 配套源码、edcbc2d5 增量及 418255 停工增量 ffcda3ff。保留员工、任职、花名册、导入、异动审批、分段、导出与清理等实现和测试 |
| 接口 | [40 个接口与办理顺序](docs/endpoints/modules/PER-api-and-sequence.md)、[Proto 和生成代码](src/backend/api/)、管理端生成客户端。平台协议及对应 Go 文件、OpenAPI 和两份 TypeScript 客户端合并了 01 与 02 差异，未重新生成 |
| 依赖与迁移 | [内部包](src/backend/app/admin/service/internal/) 中的 bookrule、cleanup 和 [迁移](src/backend/app/admin/service/internal/data/migrations/) 0007 到 0010 已随主线提供。保留 Ent、Wire、go.mod、go.sum、前端依赖锁和许可 |
| 前端 | [管理端](src/frontend/admin/vue-vben/)，104900 基线 181f9e0d、RC3 5ef2f851 和后续修订 23d77fca 的合版，共 18 个路径。列表位于 apps/admin/src/views/app/personnel，另有路由策略、调用封装与测试 |
| 清单 | [145 个变更源码路径、来源及 SHA-256](docs/handoff-02-files.tsv)，包括后端 125 个和前端 20 个，其中 2 个是配套生成客户端。其余工程文件沿用主线。第三方许可见 [声明](src/THIRD_PARTY_NOTICES.md) 和 [许可目录](src/licenses/) |

## 隔离开发环境配置

以下是接收方配置参考。使用隔离的本机空开发库和虚构账号。不要连接现有业务库、启用外部通知或将环境值写入版本库。无需重复套用补丁。

- 服务端使用 Go 1.25.7 或项目兼容工具链、PostgreSQL 17。工作目录为 `src/backend`，依赖由 `go.mod` 和 `go.sum` 固定。可用 `go build -mod=readonly ./app/admin/service/cmd/server` 构建。
- 下表是进程环境模板。实际值由接收方在本机单独提供。管理端已有 [环境模板](src/frontend/admin/vue-vben/apps/admin/.env)。浏览器可见的 Vite 变量不得当作生产机密存放。
- 经授权首次初始化专用空库时，在服务端目录使用 `go run ./app/admin/service/cmd/server init-local`。初始化会写库，完成后清除仅供初始化的环境值。正常启动用 `go run ./app/admin/service/cmd/server`，不重复初始化。迁移由项目入口管理。
- 管理端使用 Node.js 20.10 以上和 pnpm 10.19.0。在 `src/frontend/admin/vue-vben` 下执行 `pnpm install --frozen-lockfile` 与 `pnpm dev:antd`。默认本机前端端口 5666，代理指向本机服务 7788。若端口占用，先为新环境选择独立端口。

| 变量 | 仅本地配置 |
| --- | --- |
| PLAT_DSN | postgres 协议，主机 127.0.0.1，独立实例的 plat_dev 库。连接参数由本地受限配置提供 |
| PLAT_WORKSPACE、PLAT_BOOKS | 选账模式均设为 1。PLAT_DIRECTORY_ONLY 不启用 |
| PLAT_DIRECTORY_PORT | 可选，服务端和前端代理使用相同端口 |
| VITE_AES_KEY | 本地前端与后端使用同一临时传输配置，长度 16、24 或 32 字节。包内不提供值 |
| PLAT_BOOK_CODE、PLAT_BOOK_NAME、PLAT_BOOK_ZONE | 仅初始化时提供虚构账套代码、名称和 IANA 时区 |
| PLAT_ADMIN、PLAT_PASSWORD | 仅初始化时由接收方在本机生成独立演示账号及密码 |
| PLAT_APPROVAL、PLAT_ADMIN_UNTIL | 经授权的初始化依据以及带时区偏移的未来 RFC3339 截止时间 |
