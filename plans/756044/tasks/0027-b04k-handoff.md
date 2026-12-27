# 换工资卡（0027 / b04k）交接

分支 `codex/per-756044-b04k`，基线 `df64ae82`，测试库 55510。

## 已完成

- `e5454233` `data.CurrentCard`：按人员 + 业务日取唯一在用整卡，只回定位与版本，供员工详情和离职恢复复用；UTC 与 Asia/Shanghai 用例通过。
- `029cdc1f` / `c2064926`：ReadCardBasis、SubmitCard、ListCardReviews、ReturnCard、ConfirmCard 五条契约与管理端 `/admin/v1/enterprise-personnel-profile/card/{basis,submit,reviews,return,confirm}`，登记 `per_safe_log.go`、`perlog/allowlist.go` 与前端客户端。
- `9b078f07`：换卡提交/待核/退回全链走正式入口并验收：
  - `per/authority.go` 动作目录补 `requestCard`（在职、submit 节点、卡面四项可写、卡照片含原件用途）与 `checkCard`（VERIFY、review/card 节点、姓名开户行卡号持卡人只读、卡照片 original、无写入）。
  - `directory.ProfileSession` 对核对动作单独复算读取集合，强制携带独立经办人；核对候选按团队逐一复算后按回避入池。
  - 退回同事务关闭本代待核行与全部来源并释放本人换卡排他，允许另起一笔，原卡不动。
  - 用例 `TestPER0027FormalCard`、`TestPER0027CardCheckScope`（UTC 与 Asia/Shanghai 均通过）覆盖：持卡人不符 409、换键 409、同键重放、提交人看不到自己的待核、只有核对权不能提交、缺原照权不入池且不建待核、核对人退回 200 后本代关闭而原卡版本不变、退回后可换键另起。

## 未完成（下一步按此顺序）

1. 卡侧核看证明收尾：`per` 与 `data` 已把 `CARD` 纳入用途与池条件（`ViewRoute`、`OriginalSet.Valid`、`eligible`、`RequireViewed`），`directory/per_card_originals.go` 已有 `LoadCardView`/`Repo`/`RequireViewed`。还缺两件：
   - `service` 侧 `CardChecks.ReadCard`/`RevokeCard` 的实现：`ReadCard` 需从换卡修订的密封 `CARD`/`REASON` 密文重建 `CardCheck.Frozen/Current`（含 scope 摘要复核），并调用 `CardView.RequireViewed` 得出 `PhotoViewed`；`RevokeCard` 关闭该代全部核看凭据。
   - 核对人取原照的入口：复用 0019/0021 的传输与逐件回执，在 CARD 用途下给出照片字节（`ViewService.Download`），使 `RequireViewed` 能见到本人 VIEWED 记录。前端与 proto 尚未加这一条。
2. 把 `ConfirmCard` 从固定拒绝改为 `CardApplication{Operator, Source, Checks, Command}.Confirm`：需要 `ReviewClaim`（来源、代次、版本、依据摘要、`Proof` = 核看证据）、`CardCommand.Adoption`（`ProfileAdoption{Tenant, Person, Field:"CARD", Revision, Command, At}`）。`k.Proof <= 0` 或 `next() != APPLY` 一律拒绝，采用只在核对人实际看过原照后发生一次。
3. 换版重核与回收：`CardApplication.Reassess` 已就绪，需在版本变化（照片版本/整卡版本/授权版本）时触发；回收走 `RevokeCard` + `CloseReviewPool`。
4. 交付物 2 的用例：回避（本人/历任经办/代办双方不可核）、换版重核、并发确认只成功一次（第二笔 409）。
5. 方法检查：新增文件已清零；`directory/personnel_profile_session.go` 剩余 6 条在 b04p 的 `Works`/`directGrants`/`delegatedGrants`/`grantSource`/`grantWork`，`service/per_profile_production.go` 与 `personnel_profile.go` 的剩余项同属 b04p。

## 约束备忘

- 所有入口持 `roles.LockPersonnel`，卡号与原因只存密文与摘要，回执不带明文；`data.CurrentCard` 不开读卡全文的新接口。
- 不改需求、设计、表或列；`requestCard`/`checkCard` 两项要记进给 0066 的登记清单（动作目录新增）。
- 测试库 55510，数据目录 `/tmp/per756044-b08y-pg/data`；`source ~/lina/.ty-hcm-dev/env.sh` 后再用 go/pg_ctl。
