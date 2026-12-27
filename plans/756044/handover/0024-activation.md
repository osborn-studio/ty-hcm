# 0024 当面激活与专号到期停用 · 0066 登记交接

分支 `codex/per-756044-b24e`，基线 `afc1a9e1`。本文件只登记新增入口、动作和装配事实，供 0066 并入逐口核对；不改变原 17 个停用入口和真实写入开关。

## 新增 HTTP 服务与动作

服务 `PersonnelActivation`，只在选账整合模式（`svc.Directory() != nil && svc.BooksEnabled()`）注册。

| 动作 | HTTP | 鉴权 | 用途 |
| --- | --- | --- | --- |
| `PersonnelActivation.IssueActivation` | `POST /admin/v1/enterprise-personnel-activation/issue` | 登录会话；当前账套用户管理写权限 | 用户管理当面核对本人后发行或重发一次性凭据 |
| `PersonnelActivation.ConsumeActivation` | `POST /admin/v1/personnel-activation/consume` | 不要求平台会话；只认票号、单次凭据和一次性口令密文 | 本人设置密码，重放只回原结果 |
| `PersonnelActivation.ReadActivationResult` | `POST /admin/v1/enterprise-personnel-activation/result` | 登录会话；当前账套用户管理查看权限 | 丢失设密响应时只回查状态和时刻 |

请求和应答源定义：

- `api/protos/hcm/service/v1/personnel_activation.proto`：`ActivationIssueRequest/Reply`、`ActivationConsumeRequest/Reply`、`ActivationResultRequest/Reply`。
- `api/protos/admin/service/v1/i_personnel_activation.proto`：上述三个 HTTP 绑定。
- 生成物：Go 描述符、HTTP 注册文件、`api/openapi/openapi.yaml`、管理端 TypeScript 客户端。

## 0066 需逐口核对的点

- 三路径均加入 `server/http.go` 的 `registerPersonnel`，目录独立模式和未启选账整合模式不得注册。
- `IssueActivation`、`ReadActivationResult` 需要有效登录；目录模式或无选账时按实际装配拒绝。
- `ConsumeActivation` 是有意公开的凭据入口，不属于“本人路由免登录绕行”：它不携带账号、企业或账套，只按未消费票据定位，成功一次后旧票失效；0066 应把它作为独立项核对，不能与普通免登录名单混同。
- 三路径已加入 `server/per_safe_log.go` 的 `perHTTPActions` 和 `isPersonnelHTTP`，只记录固定动作与状态，不记录正文、凭据或口令。
- 三动作已加入 `perlog` 动作白名单；新增动作名固定为 `IssueActivation`、`ConsumeActivation`、`ReadActivationResult`。
- `IssueActivation` 只返回一次 `token`；同请求重放只回 `issueNo`，不返回凭据。重发会撤销旧票。
- 结果回查只返回 `status`、`issueNo`、`usedAt`、`expiresAt`，不返回凭据摘要或原文。
- 未新增表、列、迁移或角色；复用 `directory:user:read` / `directory:user:write` 和既有统一人事锁。
- 未改 `codex/per-756044-b34e` 的首次发单入口；本分支测试用既有 `data.RegisterEntry` 造待激活准备，合并时以 b34e 的正式入口替换夹具准备。

## 定时入口与动作

- 新增 `data.RunDueEntryExpiry`：按 `HcmPerDelivery kind=ENTRY_EXPIRY state=PENDING next_at<=now` 领取，每份独立事务调用既有 `RunEntryExpiry`；`RunEntryExpiry` 内走 `roles.LockPersonnelJob`。
- 新增 `cmd/server.startPersonnelEntryExpiry`：唯一服务启动、每分钟一轮、单轮 50 秒预算，首次立即执行。
- 开关与导出清理共用 `personnelCleanupEnabled`（默认关闭），不新增独立开关。
- `main.go` 已把两个停止函数都接入退出顺序；真实写入仍默认关闭。
- 该入口无 HTTP 动作，0066 不需要登记路由；需核对装配开关和关闭状态。

## NOTIFY 调查结论

- 设计 v0.7 的 `delivery` 将 `NOTIFY` 列为受控下游指令，但当前仓库只有开户登记侧写入 `HcmPerDelivery kind=NOTIFY`（`data/per_registration_repo.go`），没有 NOTIFY 发送器、处理器或回执消费者。
- 本次到期停用**未新增外部发送**，也没有改写既有 NOTIFY 投递；`TestPER0024ExpiryDue` 断言到期处理不产生或改动 NOTIFY 行。
- 建议：在通知批次补齐 NOTIFY 的持久任务消费、重试、回执和人工待核前，保持 NOTIFY 仅入队不发送；如产品要求“专号停用通知本人/HR”，需另立卡定义收件人、模板、去重键和失败回执，不能在本次到期事务内直接调用外部服务。

## 测试登记

| 验收项 | 正式测试 | 结果 |
| --- | --- | --- |
| 旧件、冒领、过期、双消费拒绝；丢失设密响应只查结果 | `server.TestPER0024ActivationHTTP` | HTTP 通过 |
| 并发双消费只有一次成功 | `server.TestPER0024ActivationConcurrent` | HTTP 通过，USED 恰 1 条 |
| 过期凭据不能设密 | `server.TestPER0024ActivationExpired` | HTTP 通过 |
| 跨企业不能发行 | `server.TestPER0024ActivationForeignTenant` | HTTP 通过 |
| 无当面核实登记不能发行 | `server.TestPER0024ActivationUnverified` | HTTP 通过 |
| 取消满 30 天到期停用 | `data.TestPER0024ExpiryDue`，`localdb.TestPER0024ExpiryJob`/`ExpiryEmployed` | 通过 |
| 定时入口开关/停止 | `cmd/server.TestPersonnelEntryExpiryGate` | 通过 |
| 低层发行、消费、切换 | `data.TestPER0024*`、`localdb.TestPER0024*`、`service.TestPER0024*` | 通过 |

运行环境：PostgreSQL `127.0.0.1:55517/plat_test`，随机隔离 schema。激活 HTTP 已分别在 `TZ=UTC`、`TZ=Asia/Shanghai` 通过，竞态模式 `-race` 通过。全量 server/localdb 包受既有 `localdb` 只接受 `/plat_dev` 的端口/库名守卫影响，未作为本次通过依据；相关定向包均通过。

## 未完成/待批次卡处理

- b34e 的首次发单正式入口未合并；合并后需把本分支测试准备替换为正式入口，再复跑三验收项。
- NOTIFY 外发和回执未实现，按上述建议另卡处理。
- 全量 `go test ./...` 未在本环境跑通（既有 `/plat_dev` 守卫），需在批次卡指定环境补跑。
