// 最后一次授权核对、映射冲突和审计失败不能留下中间状态。
package orgactivation_test

import (
	"context"
	"errors"
	"go-wind-admin/app/admin/service/internal/orgactivation"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/orgmapping"
)

// TestActivationRollback 写审计失败时目录版本、状态与企业版本均须回滚。
func TestActivationRollback(t *testing.T) {
	f := setup(t)
	id := f.reserve("预约", 0)
	row := f.revision(id, f.q.Root, 0).SaveX(f.ctx)
	fail := errors.New("注入审计失败")
	f.db.HcmEvent.Use(func(ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(context.Context, ent.Mutation) (ent.Value, error) { return nil, fail })
	})
	expect(t, orgactivation.Sync(f.ctx, f.db, f.q.TenantID), fail)
	f.unapplied(row, id)
}

// TestMappingConflict 到期停用时原账套新增了该组织的核算依赖，必须先调整真实映射。
func TestMappingConflict(t *testing.T) {
	f := setup(t)
	id := f.disabling()
	book := f.db.HcmBook.Query().OnlyX(f.ctx)
	f.db.HcmBookOrg.Create().SetTenantID(int64(f.q.TenantID)).SetBookID(book.ID).SetOrgID(int64(id)).
		SetPurpose("PRIMARY").SetBusiness("HR").SetEvidence("核准").SetValidFrom(f.q.At).ExecX(f.ctx)
	_, err := f.apply(f.q)
	expect(t, err, orgmapping.ErrConflict)
	f.auditCount(0, 0)
}
