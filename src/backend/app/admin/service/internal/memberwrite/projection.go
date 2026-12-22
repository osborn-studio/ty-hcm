// 平台成员角色唯一关联的投影写入。
package memberwrite

import (
	"context"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
)

// window 是剩余开放分配汇总出的平台投影区间。
type window struct {
	from   time.Time             // 最早开始时刻
	until  time.Time             // 最晚结束时刻
	status membershiprole.Status // 当前或预约状态
}

// SyncManagement 由受控开账在同一锁内刷新已有管理分配投影。
func SyncManagement(ctx context.Context, tx *ent.Tx, in Input) error {
	return syncProjection(ctx, tx, in)
}

// syncProjection 按同企业、成员、角色的全部账套分配重算唯一投影。
func syncProjection(ctx context.Context, tx *ent.Tx, in Input) error {
	rows, err := remainingAssignments(ctx, tx, in)
	// 剩余分配无法确认时不更新平台投影。
	if err != nil {
		return err
	}
	// 末项撤销只禁用既有投影，不制造新的授权关联。
	if len(rows) == 0 {
		return disableProjection(ctx, tx, in)
	}
	w := summarize(rows, in.At)
	row, err := tx.MembershipRole.Query().Where(membershiprole.TenantID(uint32(in.TenantID)),
		membershiprole.MembershipID(uint32(in.MembershipID)), membershiprole.RoleID(uint32(in.RoleID))).Only(ctx)
	// 首次分配建立唯一行，续配复用既有行。
	if ent.IsNotFound(err) {
		return createProjection(ctx, tx, in, w)
	}
	if err != nil {
		return err
	}
	return tx.MembershipRole.UpdateOneID(row.ID).SetStartAt(w.from).SetEndAt(w.until).SetAssignedAt(in.At).
		SetAssignedBy(uint32(in.ActorID)).SetStatus(w.status).Exec(ctx)
}

// disableProjection 在没有剩余开放分配时停用既有唯一关联。
func disableProjection(ctx context.Context, tx *ent.Tx, in Input) error {
	row, err := tx.MembershipRole.Query().Where(membershiprole.TenantID(uint32(in.TenantID)),
		membershiprole.MembershipID(uint32(in.MembershipID)), membershiprole.RoleID(uint32(in.RoleID))).Only(ctx)
	// 历史分配可能没有平台投影，无需补建一条禁用行。
	if ent.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	return tx.MembershipRole.UpdateOneID(row.ID).SetStatus(membershiprole.StatusDisabled).SetEndAt(in.At).Exec(ctx)
}

// remainingAssignments 批量读取其他账套仍开放的同成员同角色分配。
func remainingAssignments(ctx context.Context, tx *ent.Tx, in Input) ([]*ent.HcmAssignment, error) {
	return tx.HcmAssignment.Query().Where(hcmassignment.TenantID(in.TenantID), hcmassignment.MembershipID(in.MembershipID),
		hcmassignment.RoleID(in.RoleID), hcmassignment.ValidUntilGT(in.At), openAssignment(in.At)).All(ctx)
}

// summarize 在内存中汇总剩余分配，不循环查询数据库。
func summarize(rows []*ent.HcmAssignment, at time.Time) window {
	w := window{from: rows[0].ValidFrom, until: rows[0].ValidUntil, status: membershiprole.StatusActive}
	// 每个已加载分配只参与一次区间比较。
	for _, row := range rows[1:] {
		w.from = earliest(w.from, row.ValidFrom)
		w.until = latest(w.until, row.ValidUntil)
	}
	// 最早开始仍未到达时，平台关联标记为预约。
	if w.from.After(at) {
		w.status = membershiprole.StatusPending
	}
	return w
}

// earliest 返回两个时刻中的较早值。
func earliest(a, b time.Time) time.Time {
	// 新值更早时替换当前起点。
	if b.Before(a) {
		return b
	}
	return a
}

// latest 返回两个时刻中的较晚值。
func latest(a, b time.Time) time.Time {
	// 新值更晚时延伸当前终点。
	if b.After(a) {
		return b
	}
	return a
}

// createProjection 为尚无关联的成员角色建立平台投影。
func createProjection(ctx context.Context, tx *ent.Tx, in Input, w window) error {
	return projectionBuilder(tx, in, w).Exec(ctx)
}

// projectionBuilder 新建平台关联的字段和单项办理保持一致。
func projectionBuilder(tx *ent.Tx, in Input, w window) *ent.MembershipRoleCreate {
	return tx.MembershipRole.Create().SetTenantID(uint32(in.TenantID)).SetMembershipID(uint32(in.MembershipID)).
		SetRoleID(uint32(in.RoleID)).SetStartAt(w.from).SetEndAt(w.until).SetAssignedAt(in.At).
		SetAssignedBy(uint32(in.ActorID)).SetStatus(w.status)
}
