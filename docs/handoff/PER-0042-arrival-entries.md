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
- `TestPER0040ArrivalRollback`：报到写入后跟进失败，整笔回滚并可用原请求号重试。
- `TestPER0043FormalEndAttendance`、`TestPER0042ApprovedVisit`：正式用例改走新入口。

## 已知差异（需复核）

- 0043 原用例断言“有报到但无出勤交接时关闭预览返回 409”。报到入口已在同一事务登记当日跟进，该中间态无法再由正式入口产生，因此该用例改为断言关闭预览 200、关闭引用该跟进且跟进保持 `PENDING`；同批“无报到不得按未到关闭”的反证由 `TestPER0043FormalEndAbsent`、`TestPER0043FormalNoShow` 保留。
- `per_reinspect_0042_test.go` 仍以仓储层构造重验尝试（`hcm_per_arrival_check` 的 `SUBMITTED/INVALID` 版本由改期流程产生，属 0041 范围），其命令动作码已由无效的 `ARRIVE` 改为 `PER_ARRIVAL_INSPECT`。
