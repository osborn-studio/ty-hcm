// 平台用户的主兼岗仅维护 Holo 成员关系，员工任职、编制和人事异动不在此处写入。
package directory

import (
	"context"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	api "go-wind-admin/api/gen/go/identity/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/membershipposition"
	"go-wind-admin/app/admin/service/internal/data/ent/position"
)

// bookUser 服务端在锁定企业并复核登录后提供账套标识。
func (op *Operation) bookUser() bool { return op.Workspace && op.BookID > 0 }

// checkBookFields 原版用户编辑不接受扩展字段掩码，不改变已有资料。
func (op *Operation) checkBookFields() error {
	if !op.bookUser() {
		if slices.Contains(op.Mask, "description") || slices.Contains(op.Mask, "primaryPositionId") || op.Data.PrimaryPositionId != 0 {
			return ErrInvalid
		}
		return nil
	}
	// 原 User.Description 的 Ent 长度以 UTF-8 字节计。
	text := op.Data.Description
	if op.Has("description") && (!utf8.ValidString(text) || strings.ContainsRune(text, 0) || len(text) > 1023) {
		return ErrInvalid
	}
	return nil
}

// hideBookFields 旧版仅展示兼容字段，历史主岗和备注在数据库中保留。
func hideBookFields(rows []*api.DirectoryItem) {
	for _, r := range rows {
		r.PrimaryPositionId = 0
		r.Description = ""
	}
}

// activePositionWindow 已开始且未到截止时刻的岗位方可选择。
func activePositionWindow(query *ent.PositionQuery, at time.Time) {
	query.Where(position.Or(position.StartAtIsNil(), position.StartAtLTE(at)), position.Or(position.EndAtIsNil(), position.EndAtGT(at)))
}

// choosePrimary 只在本次修改岗位时核对主岗，保留历史上未指定主岗的存量关系。
func (e *userEdit) choosePrimary(ctx context.Context, db *ent.Client, ids []uint32) error {
	e.primary = e.current.PrimaryPositionId
	if !e.bookUser() || !e.Has("positionIds") && !e.Has("primaryPositionId") {
		return nil
	}
	// 只能从本成员本次实际选择的岗位中指定一个主岗。
	chosen, err := e.resolvePrimary(ids)
	if err != nil {
		return err
	}
	if chosen != e.primary && !e.canRead("position") {
		return ErrForbidden
	}
	e.primary = chosen
	return e.checkPriorPositions(ctx, db, ids)
}

// resolvePrimary 仅一岗时自动设主岗，多岗未另行指定则保留原主岗。
func (e *userEdit) resolvePrimary(ids []uint32) (uint32, error) {
	id := e.current.PrimaryPositionId
	if e.Has("primaryPositionId") {
		id = e.Data.PrimaryPositionId
		if id != 0 && !slices.Contains(ids, id) {
			return 0, ErrInvalid
		}
	}
	// 明确清空全部岗位时同时移除主岗。
	switch len(ids) {
	case 0:
		return 0, nil
	case 1:
		return ids[0], nil
	}
	if id == 0 || !slices.Contains(ids, id) {
		return 0, ErrInvalid
	}
	return id, nil
}

// checkPriorPositions 预约、到期和软删除的历史行仍可能占用 Holo 唯一键，禁止借此覆盖旧记录。
func (e *userEdit) checkPriorPositions(ctx context.Context, db *ent.Client, ids []uint32) error {
	if e.ID == 0 {
		return nil
	}
	added := omittedIDs(ids, e.current.PositionIds)
	q := db.MembershipPosition.Query().Where(membershipposition.TenantID(e.TenantID), membershipposition.MembershipID(e.member))
	// 新增岗位和切换主岗分别核对两个唯一约束。
	if e.primary != 0 && e.primary != e.current.PrimaryPositionId {
		q.Where(membershipposition.Or(membershipposition.PositionIDIn(added...),
			membershipposition.And(membershipposition.IsPrimary(true), membershipposition.PositionIDNEQ(e.current.PrimaryPositionId))))
	} else if len(added) > 0 {
		q.Where(membershipposition.PositionIDIn(added...))
	} else {
		return nil
	}
	conflict, err := q.Exist(ctx)
	if err == nil && conflict {
		return ErrInUse
	}
	return err
}

// updatePositions 先取消原主岗标记，待增删实际岗位后再指定新主岗。
func (e *userEdit) updatePositions(ctx context.Context, tx *ent.Tx) error {
	previous := e.current.PrimaryPositionId
	changed := e.bookUser() && e.primary != previous && (e.Has("positionIds") || e.Has("primaryPositionId"))
	if changed && previous != 0 {
		if err := e.markPrimary(ctx, tx, previous, false); err != nil {
			return err
		}
	}
	// 主兼岗互换不应重建原有关系。
	if e.changed("positionIds", e.current.PositionIds, e.Data.PositionIds) {
		if err := e.replacePositions(ctx, tx); err != nil {
			return err
		}
	}
	if changed && e.primary != 0 {
		return e.markPrimary(ctx, tx, e.primary, true)
	}
	return nil
}

// markPrimary 只更新本次有效关系，保留原编号、分配人和时段。
func (e *userEdit) markPrimary(ctx context.Context, tx *ent.Tx, id uint32, primary bool) error {
	n, err := tx.MembershipPosition.Update().Where(membershipposition.TenantID(e.TenantID),
		membershipposition.MembershipID(e.member), membershipposition.PositionID(id),
		membershipposition.StatusEQ(membershipposition.StatusActive), membershipposition.DeletedAtIsNil(),
		membershipposition.Or(membershipposition.StartAtIsNil(), membershipposition.StartAtLTE(e.at)),
		membershipposition.Or(membershipposition.EndAtIsNil(), membershipposition.EndAtGT(e.at))).
		SetIsPrimary(primary).SetUpdatedBy(e.ActorID).SetUpdatedAt(e.at).Save(ctx)
	if err == nil && n != 1 {
		return ErrConflict
	}
	return err
}
