// 启用名单按原单经办上下文选择同名核对人，复用统一回避和候选门店范围。
package directory

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/orgclock"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// DispatchOpeningNameReviewers 只在原单锁内重读现任经办和整组候选来源。
func DispatchOpeningNameReviewers(ctx context.Context, tx *ent.Tx, in data.NameDispatch) ([]perstore.NameSource, error) {
	if tx == nil || in.Docket == nil || in.Docket.OwnerMember <= 0 || len(in.Set.Rows) == 0 {
		return nil, nil
	}
	owner, err := dispatchOwner(ctx, tx, in.Docket)
	if err != nil || owner == nil {
		return nil, err
	}
	// 按现任账号的当前代和成员范围建立会话，失权时不派默认处理人。
	x, err := dispatchSession(ctx, tx, in, owner)
	if err != nil || x == nil {
		return nil, err
	}
	t, err := dispatchTicket(ctx, tx, x, in)
	if err != nil {
		return nil, err
	}
	return t.openingSources(ctx, tx, in)
}

// openingSources 启用原单按当前账套业务日补齐资格核验，再复用统一回避和门店范围。
func (t *approvalTicket) openingSources(ctx context.Context, tx *ent.Tx, in data.NameDispatch) ([]perstore.NameSource, error) {
	// 启用原单未带入到岗日，核对资格按当前账套业务日复核。
	day, err := orgclock.Day(t.Now, t.team.Book.TimeZone)
	if err != nil {
		return nil, err
	}
	t.body.Data.ArrivalDate = &day
	rows, err := openingCandidatePeople(ctx, tx, in)
	if err != nil {
		return nil, err
	}
	b, err := tx.HcmPersonBinding.Get(ctx, in.Docket.OwnerBindingID)
	if err != nil {
		return nil, err
	}
	// 候选人门店和整条经办链均参与回避及范围核验。
	op := &perstore.Takeover{Docket: in.Docket,
		Next: flow.Actor{MemberID: uint32(in.Docket.OwnerMember), BindingID: in.Docket.OwnerBindingID, PersonKey: b.PersonKey}}
	if err = t.candidateStores(op, rows); err != nil {
		return nil, err
	}
	t.nameReviewers(op, rows)
	return op.Reviewers, nil
}

// openingCandidatePeople 按候选集合一次读回人员行，缺行或重复即拒绝。
func openingCandidatePeople(ctx context.Context, tx *ent.Tx, in data.NameDispatch) ([]*ent.HcmPerPerson, error) {
	ids := make([]int64, 0, len(in.Set.Rows))
	for _, row := range in.Set.Rows {
		ids = append(ids, row.ID)
	}
	rows, err := tx.HcmPerPerson.Query().Where(p.TenantID(in.Docket.TenantID), p.IDIn(ids...)).Order(ent.Asc(p.FieldID)).All(ctx)
	if err != nil || len(rows) != len(ids) {
		return nil, roles.ErrConflict
	}
	return rows, nil
}
