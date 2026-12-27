// 专库验证导入发单与既有人事统一锁共同串行，业务依赖仅在测试内合成。
package service

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// activeBook59 测试中固定一份已选账套。
type activeBook59 int64

// Current 核对原账套。
func (b activeBook59) Current(id int64) bool { return int64(b) == id }

// Revision 返回本次合成选账代次。
func (b activeBook59) Revision() uint64 { return 1 }

// store59 只建立平台账号、真实绑定和企业控制行。
func store59(t *testing.T) *roles.Store {
	t.Helper()
	return roles.New(database59(t))
}

// database59 暴露同一个合成隔离库，供并发回滚后独立核对已提交结果。
func database59(t *testing.T) *ent.Client {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	db, err := localdb.OpenTest(ctx, os.Getenv("PLAT_TEST_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	if err = db.Client.Schema.Create(ctx); err != nil {
		t.Fatal(err)
	}
	// 合成账号需要真实有效的自然人绑定，才能通过平台事务核验。
	db.Client.Tenant.Create().SetID(1).SetName("合成企业").SetCode("test59").SetStatus("ON").ExecX(ctx)
	db.Client.User.Create().SetID(1).SetTenantID(1).SetUsername("synthetic59").SetStatus("NORMAL").ExecX(ctx)
	db.Client.HcmTenantGuard.Create().SetID(1).ExecX(ctx)
	db.Client.HcmAccountEpoch.Create().SetID(1).ExecX(ctx)
	db.Client.HcmPersonBinding.Create().SetUserID(1).SetPersonKey("合成经办").SetEvidenceRef("合成").SetBoundAt(time.Now().Add(-time.Hour)).ExecX(ctx)
	return db.Client
}

// TestPER0059Locked 原依赖改变先回滚，第二次锁前后相同才允许给发单器事务。
func TestPER0059Locked(t *testing.T) {
	p := previewHires(t, hireSheet(t), checkedHires)
	f := &fakeHires{}
	port := LockedHires{Store: store59(t), Actor: roles.Actor{TenantID: 1, UserID: 1, MembershipID: 1, BookID: 2, SelectionEnabled: true, Choice: activeBook59(2)}, Check: f.Recheck}
	reads, issues := 0, 0
	port.Resolve = func(k HireKey) (HireBinding, error) {
		return binding59(k, f, &reads, &issues), nil
	}
	// 只选择一个登记，分别统计依赖重取次数和实际发单次数。
	sel := directory.ImportSelection{Snapshot: p.Snapshot(), Keys: []string{p.Notices()[0].Key}}
	got, e := p.Confirm(t.Context(), p.plan.Basis.First, sel, port)
	if e != nil || len(got) != 1 || got[0].State != "FILL" || reads != 4 || issues != 1 {
		t.Fatal("依赖变化未整笔重取", e, reads, issues, got)
	}
	port.Resolve = func(HireKey) (HireBinding, error) { return HireBinding{}, roles.ErrForbidden }
	got, e = p.Confirm(t.Context(), p.plan.Basis.First, sel, port)
	if e != nil || len(got) != 1 || got[0].State != "FAILED" || issues != 1 {
		t.Fatal("拒绝后仍办理", got, e)
	}
}

// binding59 仅在本事务锁后查核业务，先后两次返回的账号集合不同。
func binding59(k HireKey, f *fakeHires, reads, issues *int) HireBinding {
	b := HireBinding{Username: "synthetic-new59"}
	b.Related = func(context.Context, *ent.Tx) ([]uint32, error) {
		*reads++
		if *reads == 1 {
			return nil, nil
		}
		return []uint32{1}, nil
	}
	// 锁前后账号集合一致才允许把事务交给发单器。
	b.Issuer = func(_ context.Context, tx *ent.Tx, v roles.AccountSnapshot) (HireIssuer, error) {
		if tx == nil || v.Now.IsZero() || *reads < 4 {
			return nil, errors.New("未锁定原登记")
		}
		*issues++
		return &fakeHireTx{db: f, key: k}, nil
	}
	return b
}
