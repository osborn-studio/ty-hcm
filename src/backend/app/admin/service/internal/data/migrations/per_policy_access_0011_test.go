// 账号身份与政策授权独立，当前配置权限必须在企业锁内按动作和实际范围复核。
package migrations

import (
	"context"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// TestPER0011PolicyAuthority 未接入授权时默认拒绝。准备授权不包含核对。
func TestPER0011PolicyAuthority(t *testing.T) {
	o := setup11(t)
	maker := person11(1)
	maker.Permit = nil
	tx, err := o.client.Tx(o.ctx)
	checkOK(t, err)
	_, err = maker.Draft(o.ctx, tx, template11(1))
	checkOK(t, tx.Rollback())
	if err == nil {
		t.Fatal("缺授权入口仍可准备")
	}
	rejectLoadOnly11(t, o)
}

// rejectLoadOnly11 实际准备后使用仅有准备资格的另一人进行审核。
func rejectLoadOnly11(t *testing.T, o office11) {
	t.Helper()
	d := o.draft11(t, template11(1))
	reviewer := person11(2)
	reviewer.Permit = loadOnly11
	tx, err := o.client.Tx(o.ctx)
	checkOK(t, err)
	_, err = reviewer.Decide(o.ctx, tx, d)
	checkOK(t, tx.Rollback())
	if err == nil {
		t.Fatal("准备权限代替了核对权限")
	}
}

// loadOnly11 模拟仅为准备授予的本次范围。
func loadOnly11(_ context.Context, _ *ent.Tx, grant perstore.PolicyGrant) bool {
	return grant.Action == "config_load" && grant.Tenant == 1 && grant.Book == 1 && grant.Company == "company-a"
}

// allowPolicy11 只向指定两名合成人授予本企业、账套、组织和公司。
func allowPolicy11(ctx context.Context, tx *ent.Tx, g perstore.PolicyGrant) bool {
	if len(g.Units) != 1 || g.Units[0] != 12 || len(g.Books) != 1 || g.Books[0] != 1 || g.User < 1 || g.User > 2 {
		return false
	}
	if g.Action == "config_confirm" {
		g.Action = "config_load"
	}
	return loadOnly11(ctx, tx, g)
}

// TestPER0011MergedReviewer 两个不同账号在起草后发生自然人归并，核对仍属于自审。
func TestPER0011MergedReviewer(t *testing.T) {
	o := setup11(t)
	mustExec(t, o.db, perInsertPerson+`(11,1,1,1,'A','0007','甲','ACTIVE','E1'),
	(12,1,2,2,'B','0008','乙','ACTIVE','E2')`)
	d := o.draft11(t, template11(1))
	mustExec(t, o.db, `UPDATE hcm_per_person SET state='MERGED',canonical_id=12 WHERE id=11`)
	o.reject11(t, 2, d)
	requireRollbackRows9(t, o.db, `SELECT state='REQUESTED' AND checker_binding_id IS NULL FROM hcm_per_policy WHERE id=$1`, d.ID)
}
