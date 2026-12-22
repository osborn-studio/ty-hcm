// 既有账号变更：核验同企业账号、成员与失效版本，并执行合法状态迁移。
package accountwrite

import (
	"context"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmaccountepoch"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	entViewer "go-wind-admin/pkg/entgo/viewer"
)

// target 聚合一次账号办理需要核验的同企业身份记录。
type target struct {
	user   *ent.User            // 未删除的平台账号
	member *ent.Membership      // 同企业、同账号的成员
	epoch  *ent.HcmAccountEpoch // 当前账号失效版本
}

// change 在调用方事务内核验并执行一项既有账号动作。
func change(ctx context.Context, tx *ent.Tx, in Input) (uint32, error) {
	// 输入与视图在任何写入之前核验。
	if !changeInputOK(tx, in) {
		return 0, ErrInvalid
	}
	if !createViewOK(ctx, in.TenantID) {
		return 0, ErrForbidden
	}
	if err := checkTenant(ctx, tx, in); err != nil {
		return 0, err
	}
	t, err := loadTarget(ctx, tx, in)
	if err != nil {
		return 0, err
	}
	if err := eligibleForChange(t, in); err != nil {
		return 0, err
	}
	// 启停与人员关联分别处理，均使用同一版本裁决。
	if in.Action == "DISABLE" || in.Action == "ENABLE" {
		return changeState(ctx, tx, in, t)
	}
	return changeBinding(ctx, tx, in, t)
}

// changeInputOK 检查必要定位字段，并按动作限制人员和核验字段。
func changeInputOK(tx *ent.Tx, in Input) bool {
	base := tx != nil && in.TenantID != 0 && in.UserID != 0 && in.MembershipID != 0 && in.ExpectedVersion > 0 &&
		!in.At.IsZero() && in.Username == "" && in.Realname == "" && in.PasswordHash == ""
	if !base {
		return false
	}
	// 绑定动作必须携带核准依据，其余动作不得夹带。
	if in.Action == "BIND" || in.Action == "REBIND" {
		return directoryTextOK(in.PersonKey) && directoryTextOK(in.EvidenceRef)
	}
	return (in.Action == "DISABLE" || in.Action == "ENABLE" || in.Action == "UNBIND") &&
		in.PersonKey == "" && in.EvidenceRef == ""
}

// memberValid 检查成员在办理时刻处于有效状态及有效期。
func memberValid(m *ent.Membership, at time.Time) bool {
	statusOK := m.Status != nil && *m.Status == membership.StatusActive
	startOK := m.StartAt == nil || !m.StartAt.After(at)
	endOK := m.EndAt == nil || m.EndAt.After(at)
	return statusOK && startOK && endOK
}

// loadTarget 批量定位所需的账号、成员和版本，任一关系不符都禁止办理。
func loadTarget(ctx context.Context, tx *ent.Tx, in Input) (target, error) {
	m, err := loadMember(ctx, tx, in)
	if err != nil {
		return target{}, err
	}
	u, err := loadUser(ctx, tx, in)
	if err != nil {
		return target{}, err
	}
	e, err := tx.HcmAccountEpoch.Get(entViewer.NewSystemViewerContext(ctx), int64(in.UserID))
	// 缺少版本证据时不能继续改变身份。
	if ent.IsNotFound(err) {
		return target{}, ErrConflict
	}
	if err != nil {
		return target{}, err
	}
	return target{user: u, member: m, epoch: e}, nil
}

// loadMember 只接受指定企业、账号下未删除的成员。
func loadMember(ctx context.Context, tx *ent.Tx, in Input) (*ent.Membership, error) {
	m, err := tx.Membership.Query().Where(membership.IDEQ(in.MembershipID), membership.TenantIDEQ(in.TenantID),
		membership.UserIDEQ(in.UserID), membership.DeletedAtIsNil()).Only(entViewer.NewSystemViewerContext(ctx))
	if ent.IsNotFound(err) {
		return nil, ErrForbidden
	}
	return m, err
}

// loadUser 只接受指定企业下未删除的平台账号。
func loadUser(ctx context.Context, tx *ent.Tx, in Input) (*ent.User, error) {
	u, err := tx.User.Query().Where(user.IDEQ(in.UserID), user.TenantIDEQ(in.TenantID), user.DeletedAtIsNil()).
		Only(entViewer.NewSystemViewerContext(ctx))
	if ent.IsNotFound(err) {
		return nil, ErrForbidden
	}
	return u, err
}

// transition 描述一种账号状态迁移。
type transition struct {
	from user.Status // 唯一合法前态
	to   user.Status // 目标状态
	ok   bool        // 动作是否受支持
}

// changeState 校验合法前态后更新账号及账号失效版本。
func changeState(ctx context.Context, tx *ent.Tx, in Input, t target) (uint32, error) {
	tr := stateTransition(in.Action)
	// 当前账号状态必须符合动作的唯一合法前态。
	if !tr.ok || t.user.Status == nil || *t.user.Status != tr.from {
		return 0, ErrInvalid
	}
	// 停用先清退权限，重新启用不恢复旧权。
	if in.Action == "DISABLE" {
		if err := revokeAccess(ctx, tx, in); err != nil {
			return 0, err
		}
	}
	if err := updateUserState(ctx, tx, in, tr); err != nil {
		return 0, err
	}
	// 每次非新建动作都推进失效版本。
	if err := advanceEpoch(ctx, tx, in); err != nil {
		return 0, err
	}
	return in.UserID, nil
}

// advanceEpoch 以期望版本为条件推进账号失效代次。
func advanceEpoch(ctx context.Context, tx *ent.Tx, in Input) error {
	n, err := tx.HcmAccountEpoch.Update().Where(hcmaccountepoch.IDEQ(int64(in.UserID)),
		hcmaccountepoch.VersionEQ(in.ExpectedVersion)).SetInvalidatedAt(in.At).AddVersion(1).Save(ctx)
	if err != nil {
		return err
	}
	// 没有命中说明锁内版本已变化。
	if n != 1 {
		return ErrConflict
	}
	return nil
}

// stateTransition 返回启停动作的唯一合法前态和目标状态。
func stateTransition(action string) transition {
	if action == "DISABLE" {
		return transition{from: user.StatusNormal, to: user.StatusDisabled, ok: true}
	}
	if action == "ENABLE" {
		return transition{from: user.StatusDisabled, to: user.StatusNormal, ok: true}
	}
	return transition{}
}

// updateUserState 以合法前态作为更新条件，避免并发下重复迁移。
func updateUserState(ctx context.Context, tx *ent.Tx, in Input, tr transition) error {
	err := tx.User.UpdateOneID(in.UserID).Where(user.StatusEQ(tr.from)).SetStatus(tr.to).Exec(ctx)
	// 前态已变化时按冲突处理，底层故障原样返回。
	if ent.IsNotFound(err) {
		return ErrConflict
	}
	return err
}

// eligibleForChange 仅在成员仍有效且身份代次未改变时允许继续。
func eligibleForChange(t target, in Input) error {
	// 成员必须在办理时刻有效。
	if !memberValid(t.member, in.At) {
		return ErrInvalid
	}
	// 版本必须在状态判断前匹配，旧请求不能覆盖新状态。
	if t.epoch.Version != in.ExpectedVersion {
		return ErrConflict
	}
	return nil
}
