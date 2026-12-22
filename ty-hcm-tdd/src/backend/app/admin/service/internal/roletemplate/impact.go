// 预览按当前和预约的成员、在途任务、角色规则和对象范围核对。
package roletemplate

import (
	"context"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmmemberscope"
)

// impact 账套数取新旧业务规则的并集，收回全部时仍显示原范围。
func (op *operation) impact(ctx context.Context, tx *ent.Tx) error {
	id := op.input.RoleId
	p, err := op.actor.TemplateReferences(ctx, tx, id, op.now.Now)
	if err != nil {
		return err
	}
	ids := op.affectedBooks()
	n, err := op.ranges(ctx, tx, ids)
	if err != nil {
		return err
	}
	op.result = &api.TemplateImpact{Members: int64(p.Members), Books: int64(len(ids)), Rules: int64(p.Rules), Tasks: int64(p.Tasks),
		Ranges: int64(n), GuardVersion: op.now.Guard, After: wireRules(op.desired)}
	return nil
}

// ranges 仅在相关账套内核对未到期且未撤销的成员范围。
func (op *operation) ranges(ctx context.Context, tx *ent.Tx, ids []int64) (int, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	now := op.now.Now
	return tx.HcmMemberScope.Query().Where(hcmmemberscope.TenantID(int64(op.actor.TenantID)), hcmmemberscope.BookIDIn(ids...),
		hcmmemberscope.RoleID(int64(op.input.RoleId)), hcmmemberscope.ValidUntilGT(now),
		hcmmemberscope.Or(hcmmemberscope.RevokedAtIsNil(), hcmmemberscope.RevokedAtGT(now))).Count(ctx)
}

// affectedBooks 去重核对变动前后的账套。
func (op *operation) affectedBooks() []int64 {
	books := map[int64]bool{}
	for _, r := range op.target.view.Current {
		books[r.BookID] = true
	}
	for _, r := range op.desired {
		books[r.BookID] = true
	}
	ids := make([]int64, 0, len(books))
	for k := range books {
		ids = append(ids, k)
	}
	return ids
}
