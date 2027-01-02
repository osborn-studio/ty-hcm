// 共用值仅传版号与缺项。实际任职、入职步骤、核卡与现卡均从主库锁内取得。
package data

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	f "go-wind-admin/app/admin/service/internal/data/ent/hcmperprofile"
	review "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// EntryProfileCheck 资料差异仅取受控核实结果。当前步骤和共享范围不取自页面。
type EntryProfileCheck struct {
	Materials func(context.Context, *ent.Tx, *EntryProfileCheck) error // 同一原单的历史确认、资料差异和恢复依据
	Operator  EntryOperator                                            // 已核实际办理人
	Revision  int64                                                    // 待办理入职修订
	Root      int64                                                    // 当前档案根
	Profile   perstore.EntryProfile                                    // 上次确认和资料差异
}

// Reconcile 自管事务先取统一账号锁，再与原单和当前档案复核。
func (k EntryProfileCheck) Reconcile(ctx context.Context, tx *ent.Tx) (perstore.EntryPlan, error) {
	if k.Revision <= 0 || k.Root <= 0 {
		return perstore.EntryPlan{}, roles.ErrInvalid
	}
	if err := k.Operator.Lock(ctx, tx, k.Revision, []int64{k.Root}); err != nil {
		return perstore.EntryPlan{}, err
	}
	return k.LockedPlan(ctx, tx)
}

// LockedPlan 已由原办理命令持锁时直接复用，避免再次从账号取锁。
func (k EntryProfileCheck) LockedPlan(ctx context.Context, tx *ent.Tx) (perstore.EntryPlan, error) {
	q := ProfileWorkQuery{Tenant: int64(k.Operator.Actor.TenantID), Person: k.Root, At: k.Operator.At}
	uses, err := LockProfileWorks(ctx, tx, q)
	if err != nil {
		return perstore.EntryPlan{}, err
	}
	keys, err := profileKeys(ctx, tx, q.Tenant, []int64{q.Person})
	if err != nil {
		return perstore.EntryPlan{}, err
	}
	k.Profile.Shared = len(uses) > 0
	if err = k.current(ctx, tx, keys); err != nil {
		return perstore.EntryPlan{}, err
	}
	// 当前范围不能替代原确认及逐项变更证据。
	if k.Materials == nil {
		return perstore.EntryPlan{}, ErrPERDependency
	}
	if err = k.Materials(ctx, tx, &k); err != nil {
		return perstore.EntryPlan{}, err
	}
	return k.Profile.Reconcile(), nil
}

// profileKeys 取保留档案和全部已核别名的人员键，按主键顺序返回。
func profileKeys(ctx context.Context, tx *ent.Tx, tenant int64, roots []int64) ([]string, error) {
	rows, err := tx.HcmPerPerson.Query().Where(p.TenantID(tenant), p.Or(p.IDIn(roots...), p.CanonicalIDIn(roots...))).
		Order(ent.Asc(p.FieldID)).Select(p.FieldPersonKey).All(ctx)
	if err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(rows))
	for _, row := range rows {
		keys = append(keys, row.PersonKey)
	}
	return keys, nil
}

// current 同一人在其他账套已经送审也要阻止恢复，不返回对方单号或人数。
func (k *EntryProfileCheck) current(ctx context.Context, tx *ent.Tx, keys []string) error {
	a := k.Operator.Actor
	all := tx.HcmPerDocket.Query().Where(d.Kind("ENTRY"), d.TenantID(int64(a.TenantID)), d.SubjectKeyIn(keys...))
	row, err := all.Clone().Where(d.BookID(a.BookID), d.RevisionID(k.Revision)).Only(ctx)
	if err != nil {
		return err
	}
	if row.PersonID != nil && *row.PersonID != k.Root {
		return roles.ErrConflict
	}
	k.Profile.Stage = row.Stage
	// 资料恢复前须检查同一人在其他账套已送出的入职单。
	if k.Profile.Recovery {
		sent, err := all.Where(d.StageIn(perstore.FrozenEntryStages()...)).Exist(ctx)
		if err != nil {
			return err
		}
		if sent {
			k.Profile.Stage = "PENDING"
		}
	}
	return k.card(ctx, tx, keys)
}

// card 采用时只认当前整卡，未决换卡仅阻止原确认继续提交。
func (k *EntryProfileCheck) card(ctx context.Context, tx *ent.Tx, keys []string) error {
	tenant := int64(k.Operator.Actor.TenantID)
	revs, err := tx.HcmRevision.Query().Where(r.TenantID(tenant), r.SubjectKeyIn(keys...)).IDs(ctx)
	if err != nil {
		return err
	}
	// 核对人失权后在原申请上换代等待重派，整卡仍未办完。
	pending, err := tx.HcmPerReview.Query().Where(review.TenantID(tenant), review.Kind("CARD"), review.RevisionIDIn(revs...), review.StateIn("PENDING", "BLOCKED")).Exist(ctx)
	if err != nil {
		return err
	}
	k.Profile.CardPending = pending
	return k.currentCard(ctx, tx, tenant)
}

// currentCard 只接受尚未结束且可追溯到密封值的整卡。
func (k *EntryProfileCheck) currentCard(ctx context.Context, tx *ent.Tx, tenant int64) error {
	k.Profile.CurrentCard = 0
	row, err := tx.HcmPerProfile.Query().Where(f.TenantID(tenant), f.PersonID(k.Root), f.FieldCode("CARD"), f.ActiveUntilIsNil(),
		f.ActiveFromLTE(k.Operator.At)).ForUpdate().Only(ctx)
	if ent.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if row.SecretID != nil {
		k.Profile.CurrentCard = row.ID
	}
	return nil
}
