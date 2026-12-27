// 首次送审按现任经办解析同名核对人，经办失权时留给接手重派。
package directory

import (
	"context"
	"fmt"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// DispatchNameReviewers 只在本单锁内取现任经办，找不到合格来源即返回空由提交写 BLOCKED。
func DispatchNameReviewers(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket, set perstore.CandidateSet, at time.Time) ([]perstore.NameSource, error) {
	if tx == nil || d == nil || d.OwnerMember <= 0 || len(set.Rows) == 0 {
		return nil, nil
	}
	b, err := tx.HcmPersonBinding.Get(ctx, d.OwnerBindingID)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	// 换绑、停用或账号失效都属于取不到现任经办，交给接手处理。
	if b.EndedAt != nil || b.UserID == 0 || b.PersonKey == "" {
		return nil, nil
	}
	ep, err := tx.HcmAccountEpoch.Get(ctx, int64(b.UserID))
	if ent.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if ep.InvalidatedAt != nil {
		return nil, nil
	}
	k := scopeproof.Key{TenantID: uint32(d.TenantID), BookID: d.BookID, UserID: uint32(b.UserID), MembershipID: uint32(d.OwnerMember), Epoch: ep.Version, At: at}
	team, err := scopeproof.TeamAt(ctx, tx.Client(), k)
	if err != nil {
		return nil, nil
	}
	x := &workSession{ctx: ctx, team: team,
		Editor: roles.Editor{Tx: tx, Actor: roles.Actor{TenantID: uint32(d.TenantID), BookID: d.BookID, UserID: uint32(b.UserID), MembershipID: uint32(d.OwnerMember)}, AccountSnapshot: roles.AccountSnapshot{Now: at}}}
	rev, err := tx.HcmRevision.Get(ctx, d.RevisionID)
	if err != nil {
		return nil, err
	}
	caseRow, err := tx.HcmCase.Get(ctx, d.CaseID)
	if err != nil {
		return nil, err
	}
	aliases, err := x.approvalAliases()
	if err != nil {
		return nil, err
	}
	t := &approvalTicket{ticket: &ticket{workSession: x, row: rev, record: caseRow}, owners: &caseOwners{docket: d}, aliases: aliases}
	t.body = approvalPayload{entryPayload: entryPayload{Object: t.issuedObject(fmt.Sprint(d.OrgID)), Store: fmt.Sprint(d.OrgID), Owner: b.PersonKey, Data: &api.PersonnelDraftData{}}}
	if d.EffectiveOn != nil {
		day := d.EffectiveOn.Format(time.DateOnly)
		t.body.Data.ArrivalDate = &day
	}
	var ids []int64
	for _, v := range set.Rows {
		ids = append(ids, v.ID)
	}
	rows, err := tx.HcmPerPerson.Query().Where(p.TenantID(d.TenantID), p.IDIn(ids...)).Order(ent.Asc(p.FieldID)).All(ctx)
	if err != nil || len(rows) != len(ids) {
		return nil, err
	}
	op := &perstore.Takeover{Docket: d, Aliases: aliases,
		Next: flow.Actor{MemberID: uint32(d.OwnerMember), BindingID: d.OwnerBindingID, PersonKey: b.PersonKey}}
	// 门店范围按候选实际归属重算，核对人须覆盖整组候选和本店。
	if err = t.candidateStores(op, rows); err != nil {
		return nil, nil
	}
	t.nameReviewers(op, rows)
	return op.Reviewers, nil
}
