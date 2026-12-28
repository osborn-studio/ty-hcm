# PER 0042 报到、亲验与消息待核入口交接

供 0066 登记的新入口与动作清单。实现在 `codex/per-756044-b42` 分支（基于 `codex/per-756044-b45` 重放后），真实写入仍关闭，全部结果来自隔离测试库。

## 新入口

| RPC | HTTP 路径 | 动作名（日志/命令） | 请求消息 | 回执消息 |
| --- | --- | --- | --- | --- |
| `ReportPersonnelArrival` | `POST /admin/v1/enterprise-personnel-arrival/report` | `PER_ARRIVAL_REPORT` | `PersonnelArrivalReport` | `PersonnelArrivalReceipt` |
| `InspectPersonnelArrival` | `POST /admin/v1/enterprise-personnel-arrival/inspect` | `PER_ARRIVAL_INSPECT` | `PersonnelArrivalInspect` | `PersonnelArrivalReceipt` |
| `RecordPersonnelArrivalMessage` | `POST /admin/v1/enterprise-personnel-arrival/message` | `PER_ARRIVAL_MESSAGE` | `PersonnelArrivalMessage` | `PersonnelArrivalReceipt` |
| `ReadPersonnelArrival` | `POST /admin/v1/enterprise-personnel-arrival/detail` | `ReadPersonnelArrival` | `PersonnelArrivalDetailRequest` | `PersonnelArrivalDetailReply` |

## 0066 需要登记的项

1. 人事安全日志动作名：`ReportPersonnelArrival`、`InspectPersonnelArrival`、`RecordPersonnelArrivalMessage`、`ReadPersonnelArrival`，已加入 `perlog/allowlist.go` 静态许可表。
2. 安全日志路径：`/admin/v1/enterprise-personnel-arrival/{report,inspect,message,detail}`，已加入 `server/per_safe_log.go` 的 `perHTTPActions` 与 `isPersonnelHTTP` 前缀。
3. 命令动作码：`PER_ARRIVAL_REPORT`、`PER_ARRIVAL_INSPECT`、`PER_ARRIVAL_MESSAGE`；均由正式入口在同一事务写入 `HcmCommand`，不接受测试直造。
4. 事实类别：`hcm_per_arrival.kind` 新增 `MESSAGE`；`REPORT`、`INSPECT` 语义不变，`kind` 为空且带亲验指向时仍按 `INSPECT` 处理（兼容旧调用）。
5. 表结构无新增：仅使用既有 `hcm_per_arrival`、`hcm_per_followup`、`hcm_per_command`，未新增表或列，也未改变已批准规则。

## 测试对应

- `TestPER0042ArrivalEntries`：三类入口、消息不产生实到、报到同事务登记当日跟进、回读。
- `TestPER0042ArrivalReplay`：同请求号重放只回原事实，换号重记同一来源被拒。
- `TestPER0042ArrivalReject`：无到岗资格 403、非法日期与缺签署 400、版本过期与重复实到 409。
- `TestPER0042ArrivalRace`：并发报到只成一笔。
- `TestPER0042ArrivalClosedWindow`：原单生效后，迟到消息与再次亲验均返回 409，不增写事实或当日跟进。
- `TestPER0042Reinspect`：记录时刻由绑定生效时刻加一分钟固定，业务日按账套时区从该时刻推导，不依赖本机时区或当前钟点。
- `TestPER0040ArrivalRollback`：报到写入后跟进失败，整笔回滚并可用原请求号重试。
- `TestPER0043FormalEndAttendance`、`TestPER0042ApprovedVisit`：正式用例改走新入口。

## 已知差异（需复核）

- 0043 原用例断言“有报到但无出勤交接时关闭预览返回 409”。报到入口已在同一事务登记当日跟进，该中间态无法再由正式入口产生，因此该用例改为断言关闭预览 200、关闭引用该跟进且跟进保持 `PENDING`；同批“无报到不得按未到关闭”的反证由 `TestPER0043FormalEndAbsent`、`TestPER0043FormalNoShow` 保留。
- `per_reinspect_0042_test.go` 仍以仓储层构造重验尝试（`hcm_per_arrival_check` 的 `SUBMITTED/INVALID` 版本由改期流程产生，属 0041 范围），其命令动作码已由无效的 `ARRIVE` 改为 `PER_ARRIVAL_INSPECT`。


## 0042 / 0040 验收项与测试

- 0042-1（26 日计划、24 日实到、25 日查验分记；24 日先锁不生成改期，原单待入职和 26 日预留保留）：`TestPER0042ApprovedVisit`、`TestPER0042EarlyVisit`、`TestPER0042GuardedArrival`、`TestPER0042Locked`、`TestPER0042Order`。
- 0042-2（撤回或退回只退新增再判，已有冲突批准拒锁，HR 核实门店时段与考勤并按日跟进）：`TestPER0042Order`、`TestPER0042Pending`、`TestPER0042ArrivalReplay`、`TestPER0042ArrivalEntries`、`TestPER0040ArrivalRollback`。
- 0042-3（解锁重验重签按 24 日重审，25 日满则两日均不增占，旧关闭失效，失权重派）：`TestPER0042Reinspect`、`TestPER0042OneFull`、`TestPER0042Pending`、`TestPER0042AllLocks`。
- 0042-4（先收消息只记来源待核；先锁不改实到日，只对实到按日跟进；先批改期则拒绝相冲突锁定）：`TestPER0042ArrivalEntries`、`TestPER0042ArrivalReplay`、`TestPER0042ArrivalClosedWindow`、`TestPER0042Message`、`TestPER0042Locked`、`TestPER0042Order`。
- 0040-1（经办兼查验可办，亲验核本人、实物和异议，代提无查验权拒绝）：`TestPER0042ApprovedVisit`、`TestPER0040ArrivalFields`、`TestPER0042ArrivalReject`、`TestPER0040Confirm`、`TestPER0040Scope`、`TestPER0040Evidence`、`TestPER0040Proxy`。
- 0040-2（一次写人员、号、工作、首段、待遇、卡、占用和事件，重复只读一份）：`TestPER0037FormalCycle`、`TestPER0042ApprovedVisit`。
- 0040-3（写入中途失败整笔回滚，续办复查原现场人资格，未亲验不自动办）：`TestPER0040ArrivalRollback`、`TestPER0040Resume`、`TestPER0042Reinspect`、`TestPER0037FormalCycle`。

## 给 0041 改期线的核对结论

- b41 合入的 `f2167f05` 早于本线 `ae131616`，缺少 `ArrivalWrite.factKind()` 对 `Kind==""` 且带 `Inspection` 的兼容，第二次亲验在 `valid()` 因类别不符返回 `ErrInvalid`（对应 `per_arrival_0042_test.go:68`），并非 `validDay`、业务日时区或测试日期写法问题。b41 合入本线最新提交后即可通过；本线未改 `validDay` 的业务判断。
- 收尾另将重验夹具改为按绑定生效时刻和账套时区固定业务日与时刻（`57c92afd`），保证 UTC、Asia/Shanghai 和本机时区任意钟点一致。

## 交付提交（`codex/per-756044-b42`）

- 契约与生成物：`8e7d4db7`（Proto 与生成）、`5eb93b71`（OpenAPI）、`4eb74b43`（TS 客户端）。
- 服务与权限：`5bba5a28`（锁内正式入口、平台绑定、路由和日志白名单）、`ae131616`（旧调用亲验类别兼容）。
- 正式测试：`806bb25c`（正式入口验收）、`009de453`、`5578fbad`（正式用例改走入口）、`dcfc0508`（生效后关窗）、`57c92afd`（重验业务日与时刻固定）。
- 文档：`d5c99f13` 与本文件收尾提交。
- 分支基于 `770168e0`；之后 `origin/codex/per-756044-b45` 又前进 7 个提交（含 `9dd8b758` 的 0029 测试 helper 修复），未合入本分支。

## 验证记录（2026-12-27，隔离库 55515，用完已停）

- `TZ=UTC go test -run '^TestPER(0036|0037|0040|0042|0043)' ./app/admin/service/internal/server/`：52 项，48 通过、4 项既有失败（见下），532.17s。
- `TZ=Asia/Shanghai go test -run '^(TestPER0029FormalOverlap|TestPER0036FormalProxy|TestPER0037Formal(Cycle|Team|Types)|TestPER0040|TestPER0042|TestPER0043)' ./app/admin/service/internal/server/`：28 项，27 通过；`TestPER0029FormalOverlap` 因基线缺 b45 的 `9dd8b758` 直授核准件测试 helper 失败（见下），309.43s。
- `go test -run '^(TestPER0040|TestPER0042)' ./app/admin/service/internal/service/ ./app/admin/service/internal/localdb/`：UTC 36 项 61.64s、Asia/Shanghai 36 项 51.03s，全部通过。
- `go test -race -run '^(TestPER0040|TestPER0042)' ./app/admin/service/internal/server/`：9 项全部通过，209.11s，无数据竞态。
- `go build -mod=readonly ./...` 7.46s、`go vet -mod=readonly ./...` 3.07s、`golangci-lint run`（data、directory、service、server、perlog）9.54s 均 0；`harness-check` 0。
- 既有失败（在本线基线和最新 `origin/codex/per-756044-b45` 均同样失败，不是本线改动引起）：`TestPER0037DifferentApplicants`、`TestPER0037FreezeApproval`、`TestPER0037LaborExemption`、`TestPER0036ForeignCard`。`TestPER0029FormalOverlap` 则因本线基线早于 b45 `9dd8b758`，缺少必要测试 helper。
- 未做：全量测试与整批验收未跑；真实写入保持关闭；0041 改期入口及必须依赖改期的场景留 b41。跨终止与重开的并发用例已于第 7 批补齐，见下。

## 第 7 批报到与终止、重开并发（2026-12-27）

- 新增正式并发用例 `TestPER0042ArrivalTerminateRace`、`TestPER0042ArrivalReopenRace`，只改测试文件，不改接口、表结构或保护。
- 报到与一人未到终止并发送审：只成一笔，另一笔回 409 `PER_CONFLICT`；报到胜出保留原席位、号额和入口，终止请求不留决定或释放；终止胜出只留未到事实，失败报到不留到岗、跟进或命令，并原子退席、退号、取消入口。
- 报到与唯一重开并发：仅重开成功，迟到报到回 409 `PER_CONFLICT`；失败报到不留到岗、跟进或命令，旧单保持释放、退号和取消入口，新单未送审前不预占席位或工号，只建立独立本人入口。
- 验证（隔离库 55515）：`TZ=UTC` 与 `TZ=Asia/Shanghai` 下新增两项各 2 项通过；UTC `-race` 两项通过且无数据竞态；`go build -mod=readonly ./...`、`go vet -mod=readonly ./...`、`golangci-lint run ./app/admin/service/internal/server/...` 均退出 0；新增测试方法检查 0。

## A 分支复核修复补充（`codex/per-756044-b42f`，2026-12-28）

按独立检查报告的 A-1～A-6 修复，分支从 `codex/per-756044-b42` 的 `7376d89a` 新开；未改表、列和已批准规则，真实写入仍关闭。

### 新增入口与动作（0066 需要登记）

| RPC | HTTP 路径 | 动作名（日志/命令） | 请求消息 | 说明 |
| --- | --- | --- | --- | --- |
| `RecordPersonnelArrivalObjection` | `POST /admin/v1/enterprise-personnel-arrival/objection` | `PER_ARRIVAL_OBJECTION` | `PersonnelArrivalObjection` | 登记本人异议 `OBJECTION` 或查验对不上 `MISMATCH`，须写明 `reason` |
| `VerifyPersonnelArrival` | `POST /admin/v1/enterprise-personnel-arrival/verify` | `PER_ARRIVAL_VERIFY` | `PersonnelArrivalVerify` | 对原消息或原异议追加 `VERIFY`（属实）或 `INVALID`（失效）事实 |

- `InspectPersonnelArrival` 在未见本人、未对照原件或 `match=false` 时写命令 `PER_ARRIVAL_MISMATCH` 并登记 `MISMATCH` 事实，须写明 `reason`，缺 `reason` 仍返回 400。
- 人事安全日志动作名 `RecordPersonnelArrivalObjection`、`VerifyPersonnelArrival` 已加入 `perlog/allowlist.go`；路径 `objection`、`verify` 已加入 `server/per_safe_log.go` 的 `perHTTPActions`。
- 命令动作码新增 `PER_ARRIVAL_MISMATCH`、`PER_ARRIVAL_OBJECTION`、`PER_ARRIVAL_VERIFY`。
- 事实类别 `hcm_per_arrival.kind` 新增 `OBJECTION`、`MISMATCH`、`VERIFY`、`INVALID`。核实或失效行的 `prior_id` 指向原消息或原异议并沿用同一 `episode_key`，`reason_ref` 指向按 `DECISION_REASON` 密封的说明，原行不改写；`MESSAGE` 行的 `actual_day` 为空，消息所指日保存在受控引用末尾的 `:day=YYYY-MM-DD`。
- 系统内提醒事件 `HcmEvent.event_code = PER_ARRIVAL_NOTICE`：对象键为 `arrivalNotice:` 加当前经办成员和绑定的摘要，正文 `{}`，沿用 `PER_FIELDS_NOTICE` 的写法，不建对外投递。
- 回执与明细新增字段：`PersonnelArrivalReceipt.reportedDay`、`result`；`PersonnelArrivalFact` 的 `result`、`reason`、`actor`、`recordedAt`、`reference`；`PersonnelArrivalDetailReply` 的 `executionState`、`issue`、`lockBasis`、`blockDigest`。`sourceRef` 改为门店记录编号文字说明，不作证据。

### 行为变化

- A-1 消息：只记消息所指业务日，不写实际到岗日，多条来源并存。未核实的消息阻断未入职（预览与写入）和独立终止；核实属实仍挡未入职，独立终止按报到、交接与原处置资格核对，核实失效后按真实结果办理；亲验仅覆盖此前登记或所指日与实到日相同的消息，迟到异日消息须核实后才能确认或独立终止。
- A-2 重放：报到、亲验、消息、对不上、异议、核实入口都先按当前身份重验本人回避和办理权，再按当前身份与请求号查原受理。同请求返回原回执，办结、受阻或版本推进后不变；只有新请求才检查单据是否仍开放。
- A-3 对不上与异议：单据仍在 ARRIVAL，不写实际日，通知当前经办，现经办用 `POST /admin/v1/enterprise-personnel-arrival/notices` 按单号读取最近 100 条提示时点；未核清或核实属实时阻断首次到岗确认，核实失效后才放行，且仍须满足原报到与亲验规则。核实属实后可按第 14 条受阻、独立终止、重填重审。重开时沿用原报到日，复核期间锁和当日出勤跟进，待核时拒绝，已承接只续未结事项。新单重新核验和审批。
- A-4 受阻回读：执行 `BLOCKED` 且原单仍在 ARRIVAL 或 ARRIVAL_LOCKED 时，核实经办或独立处置人可读报到、亲验事实、受阻原因和锁定依据；普通到岗确认人仍 409，无权 403。b45 的 0043 处置入口没有可复用的只读接口。
- A-5 来源：页面 `sourceRef` 只作文字说明记入审计事件。`proof_ref` 由服务端按企业、账套、本单、门店、成员、绑定、服务时间和受理命令生成 `arr:` 受控引用，回读为 `reference`。

### 测试对应（均走 HTTP 路由）

- A-1：`TestPER0042ArrivalMessageSources`、`TestPER0042ArrivalMessageBlocksClose`、`TestPER0042ArrivalMessageBlocksNoShowWrite`、`TestPER0042ArrivalReportInspectVerifiesMessage`、`TestPER0042ArrivalVerifyValidStillBlocksClose`、`TestPER0042ArrivalVerifyGuards`。
- A-2：`TestPER0042ArrivalReplayClosedWindow`、`TestPER0042ArrivalReplayRevalidatesIdentity`、`TestPER0042ArrivalReplayBlocked`。
- A-3：`TestPER0042ArrivalInspectMismatch`、`TestPER0042ArrivalInspectNotSeen`、`TestPER0042ArrivalSelfObjection`、`TestPER0042ArrivalIssueGuards`。
- A-4：`TestPER0042ArrivalBlockedRead`。
- A-5：`TestPER0042ArrivalControlledSource`。
- A-6：检查报告列的四个场景（消息→未入职或独立终止、办结后原请求重放、对不上或异议、受阻后获权回读）均由上述用例覆盖。“报到与终止、重开同时提交”的并发用例由 b42 原作者在 `3e1918e2` 补，本线未写。

### 提交

- 首位：A-1 `a668ba18`、A-2 `d934f89b`、A-3 `c49bd583`、A-4 `f85cbe9a`、A-5 `c1f61a72`。
- 二次接手：`e74f5690`（受阻后重放用例）、`588f5d49`（消息阻断写入与失效事实指向断言）、`b0bfa388`（未见本人或原件按对不上登记）、`b4d2ef48`（删除不再使用的旧门禁 `arrivalTicket`）、`3fd18f4a`（任务卡断点）。

### 验证记录（2026-12-28，隔离库 55532，用完已停）

- `TZ=UTC go test -mod=readonly -count=1 -run '^(TestPER0042|TestPER0040Arrival|TestPER0043Formal)' ./app/admin/service/internal/server`：通过，209.63 秒，退出 0。
- `TZ=Asia/Shanghai` 同范围：通过，174.25 秒，退出 0。
- `TZ=UTC go test -race -mod=readonly -count=1 -run '^(TestPER0042|TestPER0040ArrivalRollback|TestPER0043FormalEndAttendance)'` 同包：通过，412.68 秒，无数据竞态。
- 先红后绿：`TestPER0042ArrivalInspectNotSeen` 改前返回 400（期望 200），`b0bfa388` 后连同 `MessageBlocksClose`、`MessageBlocksNoShowWrite`、`ReplayBlocked`、`InspectMismatch`、`Reject` 共 6 项通过，约 32 秒。
- `go build -mod=readonly ./...`、`go vet -mod=readonly ./...` 均 0。`golangci-lint run`（data、directory、service、server、perlog、perstore）首次报 `arrivalTicket` unused，`b4d2ef48` 删除后复跑 0 issues。`harness-check` 对 `origin/main` 以来全部变更 Go 文件为 `map[]`。
- 未跑：全量测试；localdb、service 包的 `TestPER0042` 未重跑（本次未改这些包，也没有 server 包以外的测试直接调用到岗入口）。
- 未做：真实写入保持关闭；`PersonnelArrivalFact` 未暴露核实或失效行指向的原事实编号（库内 `prior_id` 已写，回读按事实顺序体现）；受阻回读用例未单独断言完全无权身份的 403（沿用原门禁，未改）。
