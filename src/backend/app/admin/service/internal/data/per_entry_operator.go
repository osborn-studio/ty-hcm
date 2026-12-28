// 发单后自管事务的人员操作复用公共审批查键、企业锁及业务锁顺序。
package data

import (
	"context"
	"math"
	"slices"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	epoch "go-wind-admin/app/admin/service/internal/data/ent/hcmaccountepoch"
	access "go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	person "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	m "go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/roles"
)

// EntryOperator 仅由已认证的服务端会话构造。持锁不替代动作、范围与原件核权。
type EntryOperator struct {
	Actor   roles.Actor // 平台办理人和当前账套
	Binding int64       // 本次绑定
	Person  string      // 自然人键
	At      time.Time   // 实际办理时间
}

// entrySubjects 只在当前事务保存两次查键结果，禁止跨重试复用。
type entrySubjects struct {
	owner    *EntryOwner       // 归属复核时须同时锁定的原账号
	operator EntryOperator     // 当前办理身份
	revision int64             // 原修订，允许按历史修订回查
	roots    []int64           // 受影响的人员根
	locked   *PERApprovalScope // 最后一次查键
}

// Lock 首次取锁时调用。已经进入审批命令事务的内部步骤沿用外层锁。
func (o EntryOperator) Lock(ctx context.Context, tx *ent.Tx, revision int64, roots []int64) error {
	set := entrySubjects{operator: o, revision: revision, roots: roots}
	return set.lock(ctx, tx)
}

// EntryAccountQuery 指定原单和人员根，不夹带锁外身份。
type EntryAccountQuery struct {
	Operator EntryOperator // 当前办理人
	Revision int64         // 可选原单修订
	Roots    []int64       // 受影响人员根
}

// RelatedEntryAccounts 在首次企业锁前发现同一人员与原单的全部相关账号。
func RelatedEntryAccounts(ctx context.Context, tx *ent.Tx, q EntryAccountQuery) ([]uint32, error) {
	set := entrySubjects{operator: q.Operator, revision: q.Revision, roots: q.Roots}
	return set.related(ctx, tx)
}

// lock 复核双方时将原账号也交给公共账号锁，不在企业锁内补锁。
func (set *entrySubjects) lock(ctx context.Context, tx *ent.Tx) error {
	if err := set.validateLock(tx); err != nil {
		return err
	}
	a := set.operator.Actor
	op := roles.AccountOperation{Write: true, Related: set.related}
	if set.owner != nil {
		op.TargetID = set.owner.User
	}
	if _, err := roles.LockPersonnel(ctx, tx, a, op); err != nil {
		return err
	}
	// 账号锁取得后须复查范围，不能仅凭首次收集的账号继续办理。
	ok, err := set.locked.Lock(ctx, tx)
	if err != nil {
		return err
	}
	if !ok {
		return roles.ErrWorkSetChanged
	}
	return set.operator.verify(ctx, tx)
}

// validateLock 必须提供当前账套身份以及至少一个可追溯的原修订或人员根。
func (set *entrySubjects) validateLock(tx *ent.Tx) error {
	o := set.operator
	a := o.Actor
	if tx == nil || a.BookID <= 0 || a.MembershipID == 0 || a.Epoch <= 0 || o.Person == "" || o.Binding <= 0 || o.At.IsZero() || set.revision < 0 || set.revision == 0 && len(set.roots) == 0 {
		return roles.ErrForbidden
	}
	if a.SelectionEnabled && (a.Choice == nil || !a.Choice.Current(a.BookID)) {
		return roles.ErrForbidden
	}
	return nil
}

// related 通过原修订定位同根各单，账号集合相同也须对比人员、绑定版本和修订。
func (k *entrySubjects) related(ctx context.Context, tx *ent.Tx) ([]uint32, error) {
	a := k.operator.Actor
	s := &PERApprovalScope{Tenant: int64(a.TenantID), Book: a.BookID, bindings: []int64{k.operator.Binding}}
	if k.owner != nil {
		s.bindings = append(s.bindings, k.owner.Binding)
	}
	if k.revision > 0 {
		if err := k.discoverCase(ctx, tx, s); err != nil {
			return nil, err
		}
	}
	// 首次发现和企业锁内重读必须给出相同范围。
	users, err := k.accounts(ctx, tx, s)
	if err != nil {
		return nil, err
	}
	if k.locked != nil && !s.SameKeys(*k.locked) {
		return nil, roles.ErrWorkSetChanged
	}
	k.locked = s
	return users, nil
}

// discoverCase 同根原单的历代参与方必须在账号加锁前一并发现。
func (k *entrySubjects) discoverCase(ctx context.Context, tx *ent.Tx, s *PERApprovalScope) error {
	row, err := tx.HcmRevision.Query().Where(r.TenantID(s.Tenant), r.BookID(s.Book), r.ID(k.revision)).Select(r.FieldCaseID).Only(ctx)
	if err != nil {
		return err
	}
	s.Case = row.CaseID
	return s.discover(ctx, tx)
}

// accounts 档案直接别名与未激活本人入口均在账号锁之前批量发现。
func (k *entrySubjects) accounts(ctx context.Context, tx *ent.Tx, s *PERApprovalScope) ([]uint32, error) {
	s.people = append(s.people, k.roots...)
	aliases, err := tx.HcmPerPerson.Query().Where(person.TenantID(s.Tenant), person.CanonicalIDIn(s.people...)).Order(ent.Asc(person.FieldID)).IDs(ctx)
	if err != nil {
		return nil, err
	}
	s.people = append(s.people, aliases...)
	if err = s.termAccounts(ctx, tx); err != nil {
		return nil, err
	}
	ids, err := s.accounts(ctx, tx)
	if err != nil {
		return nil, err
	}
	return entryAccounts(ctx, tx, s, ids)
}

// entryAccounts 待激活用户虽无人员绑定，也要与其他操作共用账号锁。
func entryAccounts(ctx context.Context, tx *ent.Tx, s *PERApprovalScope, ids []uint32) ([]uint32, error) {
	state := access.StateNEQ("INVALID")
	if s.Reissue {
		// 已回收到期的原账号也先加锁，能否恢复另由原绑定和平台停用依据判定。
		state = access.Or(state, access.And(access.CaseID(s.Case), access.ExpiresAtNotNil()))
	}
	entries, err := tx.HcmPerEntryAccess.Query().Where(access.TenantID(s.Tenant), access.CaseIDIn(s.cases...), state).
		Order(ent.Asc(access.FieldID)).Select(access.FieldUserID).All(ctx)
	if err != nil {
		return nil, err
	}
	// 所有关联账号只按实际平台编号加锁。
	for _, entry := range entries {
		if entry.UserID < 1 || entry.UserID > math.MaxUint32 {
			return nil, roles.ErrConflict
		}
		ids = append(ids, uint32(entry.UserID))
	}
	slices.Sort(ids)
	return slices.Compact(ids), nil
}

// verify 锁内复核原登录代次、主成员和实际绑定，禁止借用同企业另一成员。
func (o EntryOperator) verify(ctx context.Context, tx *ent.Tx) error {
	a := o.Actor
	ok, err := tx.HcmAccountEpoch.Query().Where(epoch.ID(int64(a.UserID)), epoch.Version(a.Epoch)).Exist(ctx)
	if err != nil {
		return err
	}
	if !ok {
		return roles.ErrForbidden
	}
	// 同一用户换成员也要重新验证本次选定的身份。
	ok, err = tx.Membership.Query().Where(m.ID(a.MembershipID), m.TenantID(a.TenantID), m.UserID(a.UserID), m.StatusEQ(m.StatusActive), m.DeletedAtIsNil(),
		m.Or(m.StartAtIsNil(), m.StartAtLTE(o.At)), m.Or(m.EndAtIsNil(), m.EndAtGT(o.At))).Exist(ctx)
	if err != nil {
		return err
	}
	if !ok {
		return roles.ErrForbidden
	}
	return o.verifyLogin(ctx, tx)
}

// verifyLogin 已停用、软删或换绑的账号不得继续使用原办理身份。
func (o EntryOperator) verifyLogin(ctx context.Context, tx *ent.Tx) error {
	a := o.Actor
	ok, err := tx.User.Query().Where(user.ID(a.UserID), user.TenantID(a.TenantID), user.StatusEQ(user.StatusNormal), user.DeletedAtIsNil()).Exist(ctx)
	if err != nil {
		return err
	}
	if !ok {
		return roles.ErrForbidden
	}
	// 平台账号有效仍须核对唯一的当前自然人绑定。
	bound, err := tx.HcmPersonBinding.Query().Where(b.UserID(int64(a.UserID)), b.EndedAtIsNil()).Only(ctx)
	if ent.IsNotFound(err) || ent.IsNotSingular(err) {
		return roles.ErrForbidden
	}
	if err != nil {
		return err
	}
	if bound.ID != o.Binding || bound.PersonKey != o.Person || bound.BoundAt.After(o.At) {
		return roles.ErrForbidden
	}
	return nil
}
