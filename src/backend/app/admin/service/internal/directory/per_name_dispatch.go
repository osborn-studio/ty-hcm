// 首次送审按现任经办解析同名核对人，经办失权时留给接手重派。
package directory

import (
	"context"
	"fmt"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// DispatchNameReviewers 只在本单锁内取现任经办，找不到合格来源即返回空由提交写 BLOCKED。
func DispatchNameReviewers(ctx context.Context, tx *ent.Tx, in data.NameDispatch) ([]perstore.NameSource, error) {
	if tx == nil || in.Docket == nil || in.Docket.OwnerMember <= 0 || len(in.Set.Rows) == 0 {
		return nil, nil
	}
	owner, err := dispatchOwner(ctx, tx, in.Docket)
	if err != nil || owner == nil {
		return nil, err
	}
	// 会话和预览票据都只押本单共享锁内的现任经办。
	x, err := dispatchSession(ctx, tx, in, owner)
	if err != nil || x == nil {
		return nil, err
	}
	t, err := dispatchTicket(ctx, tx, x, in)
	if err != nil || t == nil {
		return nil, err
	}
	return dispatchSources(ctx, tx, t, in)
}

// dispatchOwner 只取本单锁内未结束的现任绑定账号。
func dispatchOwner(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket) (*ent.HcmPersonBinding, error) {
	b, err := tx.HcmPersonBinding.Get(ctx, d.OwnerBindingID)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	// 换绑、停用或结束都属于取不到现任经办，交给接手处理。
	if b.EndedAt != nil || b.UserID == 0 || b.PersonKey == "" {
		return nil, nil
	}
	return b, nil
}

// dispatchSession 用账号当前代和门店范围建立办理会话，失效即不派。
func dispatchSession(ctx context.Context, tx *ent.Tx, in data.NameDispatch, b *ent.HcmPersonBinding) (*workSession, error) {
	d := in.Docket
	ep, err := tx.HcmAccountEpoch.Get(ctx, int64(b.UserID))
	if ent.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	// 范围按账号当前代重算，不沿用提交员工的历史团队。
	k := scopeproof.Key{TenantID: uint32(d.TenantID), BookID: d.BookID, UserID: uint32(b.UserID), MembershipID: uint32(d.OwnerMember), Epoch: ep.Version, At: in.At}
	team, err := scopeproof.TeamAt(ctx, tx.Client(), k)
	if err != nil {
		return nil, nil
	}
	return &workSession{ctx: ctx, team: team, Editor: roles.Editor{Tx: tx,
		Actor:           roles.Actor{TenantID: uint32(d.TenantID), BookID: d.BookID, UserID: uint32(b.UserID), MembershipID: uint32(d.OwnerMember)},
		AccountSnapshot: roles.AccountSnapshot{Now: in.At}}}, nil
}

// dispatchTicket 复用审批入口的回避与门店范围口径，预览对象只含绑定人和门店。
func dispatchTicket(ctx context.Context, tx *ent.Tx, x *workSession, in data.NameDispatch) (*approvalTicket, error) {
	d := in.Docket
	rev, err := tx.HcmRevision.Get(ctx, d.RevisionID)
	if err != nil {
		return nil, err
	}
	caseRow, err := tx.HcmCase.Get(ctx, d.CaseID)
	if err != nil {
		return nil, err
	}
	// 回避链沿用审批入口口径，审批人和候选人不能自行核对自己。
	aliases, err := x.approvalAliases()
	if err != nil {
		return nil, err
	}
	t := &approvalTicket{ticket: &ticket{workSession: x, row: rev, record: caseRow}, owners: &caseOwners{docket: d}, aliases: aliases}
	if err = t.fillEntryBody(ctx, tx, d); err != nil {
		return nil, err
	}
	return t, nil
}

// fillEntryBody 预览对象只含本店、现任绑定人和到岗日。
func (t *approvalTicket) fillEntryBody(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket) error {
	b, err := tx.HcmPersonBinding.Get(ctx, d.OwnerBindingID)
	if err != nil {
		return err
	}
	t.setDispatchBody(d, b.PersonKey)
	return nil
}

// setDispatchBody 批量待办和派发按相同的原单门店与当前经办构造授权输入。
func (t *approvalTicket) setDispatchBody(d *ent.HcmPerDocket, person string) {
	t.body = approvalPayload{entryPayload: entryPayload{Object: t.issuedObject(fmt.Sprint(d.OrgID)), Store: fmt.Sprint(d.OrgID), Owner: person, Data: &api.PersonnelDraftData{}}}
	if d.EffectiveOn != nil {
		day := d.EffectiveOn.Format(time.DateOnly)
		t.body.Data.ArrivalDate = &day
	}
}

// dispatchSources 门店范围按候选实际归属重算，核对人须覆盖整组候选和本店。
func dispatchSources(ctx context.Context, tx *ent.Tx, t *approvalTicket, in data.NameDispatch) ([]perstore.NameSource, error) {
	d := in.Docket
	// 候选行必须整组存在，缺一人即视为暂无可派来源。
	rows, err := dispatchPeople(ctx, tx, d, in.Set.Rows)
	if err != nil {
		return nil, err
	}
	b, err := tx.HcmPersonBinding.Get(ctx, d.OwnerBindingID)
	if err != nil {
		return nil, err
	}
	parties, err := perstore.LoadParties(ctx, tx, d)
	if err != nil {
		return nil, err
	}
	// 核对自己提交或经办的单据，整条经办链都进入回避范围。
	op := &perstore.Takeover{Docket: d, Parties: parties, Aliases: t.aliases,
		Next: flow.Actor{MemberID: uint32(d.OwnerMember), BindingID: d.OwnerBindingID, PersonKey: b.PersonKey}}
	if err = t.candidateStores(op, rows); err != nil {
		return nil, nil
	}
	t.nameReviewers(op, rows)
	return op.Reviewers, nil
}

// dispatchPeople 按冻结候选号取回整组人员，任一缺失都不派发。
func dispatchPeople(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket, cands []perstore.Candidate) ([]*ent.HcmPerPerson, error) {
	ids := make([]int64, 0, len(cands))
	for _, v := range cands {
		ids = append(ids, v.ID)
	}
	rows, err := tx.HcmPerPerson.Query().Where(p.TenantID(d.TenantID), p.IDIn(ids...)).Order(ent.Asc(p.FieldID)).All(ctx)
	if err != nil || len(rows) != len(ids) {
		return nil, err
	}
	return rows, nil
}
