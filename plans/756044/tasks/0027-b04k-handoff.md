# 换工资卡（0027 / b04k）交接

## 本次续办

- 撤权、退回、分块复核、空池拦截、换代恢复、受托核对和过期说明分别见 `554ed092`、`52e38a1a`、`457d8826`、`8261cd0e`、`7d5021ed`、`9f92f9d6`、`2dd4e2f7`。
- 通用上传和换照失效从 `f6d4f32e` 接入，`04682540` 补齐姓名、证件材料的实际权限和 HTTP 用例。[接口用法](../../../docs/endpoints/modules/PER-profile-material.md)给出各阶段请求和回执。本人分支 `765f393b` 与本分支的 UploadRepo 及分块存储实现相同，沿用 Begin、Receive、Attach、Sweep，只切换权限守卫及办理稿归单。未引入本人自办换卡。
- `2ddd5783` 普通合并识别终版 `20c18713`，`d3cad8e1` 将三项比对结果投影到待核列表。TestPER0027CardWorkerHints 经真实后台轮次和合成本机识别响应验证，未接真实引擎。TestPER0066Bindings 已覆盖核看、展示及上传。
- 定向验证、端口和边界详见[任务卡末尾](0027-756044-task.md)。下文保留上次接手前的历史记录。

## 历史快照

分支 `codex/per-756044-b04k`，基线 `df64ae82`，测试库 55510（本轮用 `/tmp/per756044-b08y-pg/data`，当前已停止）。

## 已完成

- `e5454233` `data.CurrentCard`：按人员 + 业务日取唯一在用整卡，只回定位与版本，供员工详情和离职恢复复用；UTC 与 Asia/Shanghai 用例通过。
  - 位置：`src/backend/app/admin/service/internal/data/per_card_current.go`，`CurrentCard(ctx context.Context, db *ent.Client, q CardQuery) (CardCurrent, error)`；测试 `data/per_card_current_test.go`。
- `029cdc1f` / `c2064926`：ReadCardBasis、SubmitCard、ListCardReviews、ReturnCard、ConfirmCard 五条契约与管理端 `/admin/v1/enterprise-personnel-profile/card/{basis,submit,reviews,return,confirm}`，登记 `per_safe_log.go`、`perlog/allowlist.go` 与前端客户端。
- `9b078f07`：换卡提交/待核/退回全链走正式入口并验收（`requestCard`/`checkCard` 动作目录、独立核对候选、退回关闭来源并释放排他）。
- 本轮（aab310bb 之后）完成卡侧核看证明、确认采用、换版重核回收与正式 HTTP 用例：
  - `service/per_card_checks.go`：生产 `CardChecks`；`ReadCard` 从换卡修订冻结的 scope_basis/profile/works/name/subject/submitter/photo/edition 与当前锁内资料、提交人当前授权、核对人当前授权和逐件 VIEWED 回执重建 `CardCheck.Frozen/Current/Checker/PhotoViewed`；`RevokeCard` 要求本代全部来源已关闭；`StampCard` 只在原照已展示后签发 `hcm_per_evidence` 核看证据。
  - `service/per_card_confirm.go`：`ConfirmCard` 接入 `CardApplication.Decision/Confirm/Reassess`。同键先回读；未看原照、非 APPLY、提交人/核对人权变、原卡/照片/范围变化一律拒绝；`INVALID` 整单失效、`REASSIGN` 升代挂起并关闭旧池/撤销核看；仅 APPLY 时服务端生成证明、一次采用 `CARD` 现值并回读版本。
  - `service/per_card_display.go` + proto `ReadCardPhoto`/`DisplayCardPhoto`（`/card/photo`、`/card/display`）：核对人按本代待核读取原照并登记 VIEWED，复用 0019/0021 的 `ViewService.Download` 与逐件回执；查看前重算当前 `checkCard` 完整授权；`data.ViewRepo.CardShown` 仅用于 CARD 用途。
  - `directory/per_card_originals.go`：按修订原照定位真实原件/密文/当前用途/原单有效修订，补全 `UID/Scope/Case/ViewRev/Source/Person`；`LoadCardView` 拆到方法检查限制内。
  - `data/per_card_change.go`：换卡修订正文追加冻结范围、整卡摘要、工作集、姓名、主体与提交人授权；`data/per_card_repo.go` 不变。
  - `service/per_card_production.go`：`cardPhoto` 接受本人入职正式上传并绑定本人主体的整卡照片；提交修订写入冻结字段。
  - `directory/personnel_profile_session.go`：抽出 `GrantScope`、`MemberGrants`、`CheckCardGrants`，提交人/核对人授权在核对锁内按同一成员重算；`per_card_checkers.go` 同步。
  - 测试 `server/per_card_0027_test.go`：`TestPER0027FormalCardConfirm`（两家公司一次采用、同键重放、换键 409）、`TestPER0027CardReassess`（核对人失权 BLOCKED 换代/提交人失权 INVALID、旧池关闭、原卡不变）、`TestPER0027CardConfirmRace`（并发确认仅一次 200，另一次 409）；原有 `TestPER0027FormalCard`、`TestPER0027CardCheckScope` 保留并改用正式入职上传的整卡照片，不手插附件。
  - `data.CurrentCard` 两时区用例、本线 `^TestPER0027` 四包两时区、`^TestPER0026` 五包 UTC、server/localdb `-race` 竞态用例通过；`go build ./...`、`go vet ./...`、`golangci-lint run ./...` 为 0。

## 未完成与边界

- 方法检查：`harness-check/check` 为 0。为让整条分支为零，同时把 `service/per_profile_production.go`（LockProfile、profileContext、SaveProfile、finishPhone）与 `service/personnel_profile.go`（ChangeProfilePhone）做行为不变的拆分/注释整理；未改姓名、证件业务逻辑。
- 新卡照片上传与自动识别比对：本轮四个正式 HTTP 入口按请求引用已有上传原件（`photoId/photoEdition`），核看与证据链复用现有查看仓储；没有新增独立上传 RPC，也未把识别任务接入换卡原单，核对人识别结论由确认请求携带、服务端只核授权/原照展示/证据。后续若要把“自动比对”做成卡单任务，需补上传/识别入口并让 `ReadCard` 从识别仓储取结论。
- 0066 登记清单（本轮新增路由，均只在 `PersonnelProfile` 服务）：
  - `POST /admin/v1/enterprise-personnel-profile/card/photo` → `ReadCardPhoto`
  - `POST /admin/v1/enterprise-personnel-profile/card/display` → `DisplayCardPhoto`
  - 连同之前已接通但 0066 测试尚未登记的 `card/basis`→ReadCardBasis、`card/submit`→SubmitCard、`card/reviews`→ListCardReviews、`card/return`→ReturnCard、`card/confirm`→ConfirmCard；`CardReviewItem` 新增 `basis` 字段。

## 约束备忘

- 所有入口持 `roles.LockPersonnel`，卡号与原因只存密文与摘要，回执不带明文；`data.CurrentCard` 不开读卡全文的新接口。
- 不改需求、设计、表或列；`requestCard`/`checkCard` 两项已记入给 0066 的登记清单（动作目录新增）。
- 测试库 55510，数据目录 `/tmp/per756044-b08y-pg/data`；`source ~/lina/.ty-hcm-dev/env.sh` 后再用 go/pg_ctl。测试后已停止本线数据库。
