// 派出和接收的期间核验依据实际两侧，不按目标对象是否存在计数。
package directory

import (
	"context"
	"os"
	"slices"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/pkg/entgo/viewer"
)

// periodSession17 在独立空库实查锁期，保留本次传入仓储的公司清单供比对。
func periodSession17(t *testing.T) *workSession {
	t.Helper()
	dsn := os.Getenv("PLAT_TEST_DSN")
	if dsn == "" {
		t.Skip("未提供隔离库")
	}
	// 只允许 OpenTest 创建并回收隔离模式。
	ctx := viewer.NewSystemViewerContext(t.Context())
	db, err := localdb.OpenTest(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	if err = db.Prepare(ctx); err != nil {
		t.Fatal(err)
	}
	return periodTx17(t, db.Client)
}

// periodTx17 所有期间查询共用同一测试事务，结束后回滚。
func periodTx17(t *testing.T, client *ent.Client) *workSession {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	x := &workSession{ctx: ctx}
	var err error
	// 期间查询仍响应测试取消，事务由清理函数单独回滚。
	x.Tx, err = client.Tx(context.WithoutCancel(ctx))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		// 期间查询没有提交路径，回滚必须成功。
		if err := x.Tx.Rollback(); err != nil {
			t.Error(err)
		}
	})
	return x
}

// TestPER0017PeriodSides 同店换雇主与跨店同雇主都要保留两侧，只有同店同公司核对一次。
func TestPER0017PeriodSides(t *testing.T) {
	x := periodSession17(t)
	for _, c := range []struct {
		store, company string   // 目标店和目标公司。
		want           []string // 传入真实锁期查询的公司顺序。
	}{
		{"1", "A", []string{"A"}}, {"1", "B", []string{"A", "B"}},
		{"2", "A", []string{"A", "A"}}, {"2", "B", []string{"A", "B"}},
	} {
		t.Run(c.store+c.company, func(t *testing.T) {
			e := periodEntry17(x, c.store, c.company)
			if err := e.periods("BLOCK"); err != nil || !slices.Equal(e.closing.Periods.Companies, c.want) {
				t.Fatal("期间使用了错误的公司清单", e.closing.Periods.Companies, err)
			}
		})
	}
}

// periodEntry17 锁定同一业务日和原单雇主，仅替换本次受理的目标。
func periodEntry17(x *workSession, store, company string) *entryExecution {
	p := &approvalTicket{ticket: &ticket{workSession: x, row: &ent.HcmRevision{FormKey: "transfer"}}}
	p.body.Term = &perstore.TermProof{Axis: "TRANSFER", Day: "2028-02-29", Company: "A", Store: "1", Target: &perstore.TransferTarget{}}
	p.body.Term.Target.Store, p.body.Term.Target.Company = store, company
	r := &perstore.ExecutionRecord{Docket: &ent.HcmPerDocket{TenantID: 1, BookID: 1, CompanyKey: "A", Kind: "TRANSFER"}, Row: &ent.HcmExecution{},
		Instruction: &ent.HcmPerInstruction{EffectiveDay: time.Date(2028, 2, 29, 0, 0, 0, 0, time.UTC)}}
	return &entryExecution{approvalTicket: p, registered: r}
}
