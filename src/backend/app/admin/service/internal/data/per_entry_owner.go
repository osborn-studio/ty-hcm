// 原账号的职工本人关联和可恢复停用来源。
package data

import (
	"context"
	"encoding/json"
	"go-wind-admin/app/admin/service/internal/accountwrite"
	"go-wind-admin/app/admin/service/internal/data/ent"
	binding "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	m "go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"time"
)

// EntryOwner 仅携带已核账号标识，任职状态在当前办理事务内重算。
type EntryOwner struct {
	User    uint32 // 已核原账号
	Member  uint32 // 同企业主成员
	Binding int64  // 当前自然人绑定
	Epoch   int64  // 锁内账号代次
}

// EntryStop 对应平台账号停用来源，历史只结束不抹除。
type EntryStop struct {
	Kind   string     `json:"kind"`            // 离职或专号到期
	Source int64      `json:"source,string"`   // 工作或命令标识
	Epoch  int64      `json:"epoch,string"`    // 停用后代次
	From   time.Time  `json:"from"`            // 起点
	Until  *time.Time `json:"until,omitempty"` // 解除时刻
}

// ownerEpoch 复核平台账号、代次和主成员，禁用原因不明不能恢复。
func (in EntryRegistration) ownerEpoch(ctx context.Context, tx *ent.Tx, employed bool) (int64, error) {
	o := in.Owner
	if in.Login != "" || in.Name != "" || o.Binding <= 0 || o.User == 0 || o.Member == 0 || o.Epoch <= 0 {
		return 0, accountwrite.ErrInvalid
	}
	if err := in.checkOwner(ctx, tx); err != nil {
		return 0, err
	}
	e, err := tx.HcmAccountEpoch.Get(ctx, int64(o.User))
	if err != nil {
		return 0, err
	}
	// 换绑、撤权及其他停用均需重新核准。
	if e.Version != o.Epoch {
		return 0, accountwrite.ErrConflict
	}
	return in.accountState(ctx, tx, e, employed)
}

// accountState 仅平台正常账号或有确定可恢复依据的停用账号能继续。
func (in EntryRegistration) accountState(ctx context.Context, tx *ent.Tx, e *ent.HcmAccountEpoch, employed bool) (int64, error) {
	o := in.Owner
	u, err := tx.User.Query().Where(user.ID(o.User), user.TenantID(in.Tenant), user.DeletedAtIsNil()).Only(ctx)
	if err != nil {
		return 0, err
	}
	if u.Status == nil {
		return 0, accountwrite.ErrForbidden
	}
	// 已启用者保持原工作权限和代次。
	if *u.Status == user.StatusNormal {
		return e.Version, nil
	}
	if *u.Status != user.StatusDisabled || employed {
		return 0, accountwrite.ErrForbidden
	}
	return in.restore(ctx, tx, e)
}

// checkOwner 任何错误都不能退回到新建账号。
func (in EntryRegistration) checkOwner(ctx context.Context, tx *ent.Tx) error {
	o := in.Owner
	if err := o.activeMember(ctx, tx, in.Tenant, in.At); err != nil {
		return err
	}
	return in.ownerBinding(ctx, tx)
}

// ownerBinding 同一人的已核身份必须与发单时锁定的原绑定一致。
func (in EntryRegistration) ownerBinding(ctx context.Context, tx *ent.Tx) error {
	o := in.Owner
	b, err := tx.HcmPersonBinding.Query().Where(binding.ID(o.Binding), binding.UserID(int64(o.User)),
		binding.BoundAtLTE(in.At), binding.EndedAtIsNil()).Only(ctx)
	if ent.IsNotFound(err) {
		return accountwrite.ErrForbidden
	}
	if err != nil {
		return err
	}
	if b.PersonKey == in.Subject {
		return nil
	}
	// 合并旧档的账号绑定可能保存旧别名键，沿核准归并链确认同一人。
	ok, err := mergedSubject(ctx, tx, subjectMerge{Tenant: in.Tenant, OldKey: b.PersonKey, NewKey: in.Subject})
	if err != nil {
		return err
	}
	if !ok {
		return accountwrite.ErrForbidden
	}
	return nil
}

// activeMember 受理、签发和消费都锁定本人有效主成员。
func (o EntryOwner) activeMember(ctx context.Context, tx *ent.Tx, tenant uint32, at time.Time) error {
	_, err := tx.Membership.Query().Where(m.ID(o.Member), m.UserID(o.User), m.TenantID(tenant), m.IsPrimary(true),
		m.DeletedAtIsNil(), m.StatusEQ(m.StatusActive), m.Or(m.StartAtIsNil(), m.StartAtLTE(at)), m.Or(m.EndAtIsNil(), m.EndAtGT(at))).ForUpdate().OnlyID(ctx)
	if ent.IsNotFound(err) {
		return accountwrite.ErrForbidden
	}
	return err
}

// entryProof 区分系统故障与核实依据不足。
func entryProof(ok bool, err error) error {
	if err != nil {
		return err
	}
	if !ok {
		return accountwrite.ErrForbidden
	}
	return nil
}

// restore 平台重新启用只推进代次，旧授权仍保持清退。
func (in EntryRegistration) restore(ctx context.Context, tx *ent.Tx, e *ent.HcmAccountEpoch) (int64, error) {
	history, err := endEntryStops(e, in.At)
	if err != nil {
		return 0, err
	}
	// 复用平台启用前态及版本检查。
	o := in.Owner
	_, err = accountwrite.Apply(ctx, tx, accountwrite.Input{TenantID: in.Tenant, UserID: o.User, MembershipID: o.Member,
		Action: "ENABLE", ExpectedVersion: o.Epoch, At: in.At})
	if err != nil {
		return 0, err
	}
	return e.Version + 1, tx.HcmAccountEpoch.UpdateOneID(e.ID).SetStopSources(history).Exec(ctx)
}

// endEntryStops 非本次代次、无来源或来源未核均拒绝。
func endEntryStops(e *ent.HcmAccountEpoch, at time.Time) (json.RawMessage, error) {
	var rows []EntryStop
	if json.Unmarshal(e.StopSources, &rows) != nil {
		return nil, accountwrite.ErrForbidden
	}
	found := false
	// 每条尚未结束的来源都必须允许恢复。
	for i, s := range rows {
		if s.Until != nil && !s.Until.After(at) {
			continue
		}
		if s.Kind != "EXIT" && s.Kind != "ENTRY_EXPIRED" || s.Source <= 0 || s.Epoch != e.Version || s.From.IsZero() || s.From.After(at) {
			return nil, accountwrite.ErrForbidden
		}
		rows[i].Until = &at
		found = true
	}
	return saveStops(rows, found)
}

// saveStops 至少解除一项本次代次的停用，空记录不能恢复。
func saveStops(rows []EntryStop, found bool) (json.RawMessage, error) {
	if !found {
		return nil, accountwrite.ErrForbidden
	}
	return json.Marshal(rows)
}
