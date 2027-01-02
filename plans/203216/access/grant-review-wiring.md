# 待核授权接线

代码在 `codex/hrm-g02-grants`。**第 1 到 4 步已在 2027-01-01 做完**，接口和页面都可用，并已合入本机预览。第 5 步另开任务。

## 现在的行为

- 已清点的企业里，角色范围页和个人授权面板提交的新授权如果没有核准件，只存一份申请（`hcm_command` 的 `GRANT_HOLD` 和对应事件）。授权表、角色投影和来源依据都不写。
- 接口返回 409，原因码 `GRANT_HELD`。这个 409 表示申请已经存下，页面不要提示“失败请重试”。
- 用户编辑页（`enterprise-users/editor`）仍然整笔拒绝，原因码 `GRANT_UNAPPROVED`。页面说明没有办理也没有存为待核，并保留已填内容，见第 5 步。

## 1. 生成代码

按仓库现有方式生成 `hcm/service/v1/grant_holds.proto` 和 `admin/service/v1/i_grant_hold.proto`。

## 2. 新增 `service/grant_holds.go`

```go
// 待核授权的查看、核准和放弃。
package service

import (
	"context"
	"errors"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/allocation"
	"go-wind-admin/app/admin/service/internal/grantbasis"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ListGrantHolds 只列当前账套未处理的申请。
func (s *Platform) ListGrantHolds(ctx context.Context, _ *api.Empty) (*api.GrantHoldList, error) {
	a, err := s.admin(ctx)
	if err != nil {
		return nil, scopeError(err)
	}
	rows, err := s.allocations.GrantHolds(ctx, a)
	if err != nil {
		return nil, scopeError(err)
	}
	out := &api.GrantHoldList{}
	for _, r := range rows {
		d := r.Detail
		out.Items = append(out.Items, &api.GrantHold{Id: r.ID, Initiator: r.Initiator, CreatedAt: r.At.UTC().Format(time.RFC3339),
			Lone: r.Lone, Kind: d.Kind, UserId: d.User, Scope: d.Scope, Direct: d.Direct})
	}
	return out, nil
}

// ApproveGrantHold 核准人身份、范围和期限都在锁内重新核对。
func (s *Platform) ApproveGrantHold(ctx context.Context, q *api.GrantHoldDecision) (*api.GrantHoldReceipt, error) {
	a, err := s.admin(ctx)
	if err != nil {
		return nil, scopeError(err)
	}
	in := allocation.HoldDecision{ID: q.GetId(), User: q.GetUserId(),
		Evidence: grantbasis.Evidence{Proof: q.GetProof(), Independent: q.GetIndependent(), Jobs: q.GetJobs()}}
	row, err := s.allocations.ApproveGrantHold(ctx, a, in)
	// 与 GetAllocation 相同。多账套新成员在本账套还没有记录时，改用全企业复验。
	if errors.Is(err, roles.ErrNotFound) && s.BooksEnabled() {
		a.RequireShared = true
		row, err = s.allocations.ApproveGrantHold(ctx, a, in)
	}
	if err != nil {
		return nil, scopeError(err)
	}
	return &api.GrantHoldReceipt{Id: q.GetId(), GrantId: row}, nil
}

// DropGrantHold 放弃后申请不能再核准。
func (s *Platform) DropGrantHold(ctx context.Context, q *api.GrantHoldDrop) (*api.GrantHoldReceipt, error) {
	a, err := s.admin(ctx)
	if err != nil {
		return nil, scopeError(err)
	}
	if err = s.allocations.DropGrantHold(ctx, a, q.GetId()); err != nil {
		return nil, scopeError(err)
	}
	return &api.GrantHoldReceipt{Id: q.GetId()}, nil
}
```

已编译，4 条接口测试 `TestPERGrantHoldHTTP*` 通过：核准、拒绝、放弃、普通员工和未登录的人。

## 3. 注册服务

`server/http.go` 的 `registerDirectory`，在 `RegisterEnterpriseAccessHTTPServer` 后加一行：

```go
admin.RegisterGrantHoldReviewHTTPServer(s, svc)
```

## 4. 页面（已做）

- 入口「待核授权」在**用户管理**和**角色管理**两页的工具栏，按钮上显示待核数量。最初只放在角色管理，实际走一遍才发现：个人授权在用户管理提交，管理员找不到去哪里核准。提交后关闭抽屉，数量会立即更新。
- 是否显示入口由服务端决定。不是系统管理员的人看不到，直接调接口也返回 403。

- 待核清单：`lone` 为真时提示“现在没有另一位系统管理员能核准这份申请”。判断与核准接口用同一份资格。
- 核准时必须填写核准件编号，并在“独立授权”和“对应的雇佣工作”里选一项。这两项决定离职时授权怎么处理，不要替核准人默认。
- 角色范围页和个人授权面板遇到 `GRANT_HELD` 时显示“已存为待核”，并清空当前表单。
- 确认之前就说明会存为待核。角色范围的预览写在 `after` 第一行，个人授权的预览用 `DirectImpact.pending`，由 `directgrant` 填写。
- 核准抽屉里填过编号、依据或工作后，关闭、返回和重新读取都先问一次。没收到结果时写明可能已经办成。
- 页面只用新版公共组件（`OsNotice`、`OsFacts`、`OsState`），页脚共用 `access.css` 的 `.access-actions`。手机宽度下整屏显示，选项一行一个。

## 5. 用户编辑页（服务端未做）

这个页面把建账号、关联人员和授权放在一次提交里，服务端缺核准件时整笔拒绝，不存申请。角色管理的成员办理用的是同一个组件和接口，行为相同。

页面已经做了两件事：

- 收到 `GRANT_UNAPPROVED` 时写明整份没有办理、也没有存为待核，留在填写页。补齐核准件或去掉新增的授权后可以再次预览。
- 收到 `GRANT_HELD` 的处理已经接好（清空申请，提示已存为待核）。服务端支持后不用再改页面。

要支持待核，需要改 `directory/editor_apply.go` 和 `allocation/editor_batch.go`，建议单独开任务。

## 6. 撤回版本

- 撤回前先把待核申请全部核准或放弃。旧版本不认识这些申请，但它们不是授权，留着也不会生效。
- 有未处理的申请时，切换核对（`reconcile` 的 `CanSwitch`）会报告有未决受理。核准或放弃后恢复正常。升级建库不受影响。
