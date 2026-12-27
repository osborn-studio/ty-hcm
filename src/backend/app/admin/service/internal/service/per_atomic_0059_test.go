// 用两个独立事务验证登记串行和回滚，发单回执仅在隔离测试中使用合成数据。
package service

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"sync"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0059Atomic 两个并发确认只产生一个测试账号和一份测试回执，不依赖进程互斥。
func TestPER0059Atomic(t *testing.T) {
	ctx := viewer.NewSystemViewerContext(t.Context())
	p, db := previewHires(t, hireSheet(t), checkedHires), database59(t)
	port := atomic59(db, false)
	var group sync.WaitGroup
	replies := make(chan HireResult, 2)
	// 两个请求只共享已经冻结的预检输入，各自向数据库取锁。
	for range 2 {
		group.Go(func() { replies <- confirm59(ctx, p, port) })
	}
	group.Wait()
	// 先返回的一方不固定，按业务状态核对同一个实际回执。
	a, b := <-replies, <-replies
	if a.State == "ACCEPTED" {
		a, b = b, a
	}
	if a.State != "FILL" || b.State != "ACCEPTED" || a.Case <= 0 || a.Case != b.Case {
		t.Fatal("未按原单唯一受理", a.State, b.State)
	}
	count59(t, ctx, db, 1)
}

// TestPER0059AtomicRollback 模拟同一事务已暂写账号及命令但签发最后一步失败，不能留下任何一方。
func TestPER0059AtomicRollback(t *testing.T) {
	ctx := viewer.NewSystemViewerContext(t.Context())
	p, db := previewHires(t, hireSheet(t), checkedHires), database59(t)
	if got := confirm59(ctx, p, atomic59(db, true)); got.State != "FAILED" || got.Case != 0 {
		t.Fatal("未确认回滚", got.State)
	}
	count59(t, ctx, db, 0)
	if got := confirm59(ctx, p, atomic59(db, false)); got.State != "FILL" || got.Case <= 0 {
		t.Fatal("重新核权未能受理", got.State)
	}
	count59(t, ctx, db, 1)
}

// count59 统计同一主库的账号、测试命令及回执，初始仅有办理账号。
func count59(t *testing.T, ctx context.Context, db *ent.Client, n int) {
	t.Helper()
	if db.User.Query().CountX(ctx) != 1+n || db.HcmCommand.Query().CountX(ctx) != n || db.HcmEvent.Query().CountX(ctx) != n {
		t.Fatal("并发重复或部分提交")
	}
}

// confirm59 只选同一份已通过预检的登记。
func confirm59(ctx context.Context, p HirePreview, port LockedHires) HireResult {
	sel := directory.ImportSelection{Snapshot: p.Snapshot(), Keys: []string{p.Notices()[0].Key}}
	r, e := p.Confirm(ctx, p.plan.Basis.First, sel, port)
	if e != nil || len(r) != 1 {
		return HireResult{}
	}
	return r[0]
}

// atomic59 仅提供测试用的原单读取及同事务故障点，事务和锁均走实际入口。
func atomic59(db *ent.Client, fail bool) LockedHires {
	a := roles.Actor{TenantID: 1, UserID: 1, MembershipID: 1, BookID: 2, SelectionEnabled: true, Choice: activeBook59(2)}
	port := LockedHires{Store: roles.New(db), Actor: a, Check: (&fakeHires{}).Recheck}
	port.Resolve = func(k HireKey) (HireBinding, error) {
		b := HireBinding{Username: fmt.Sprint("syn-atomic-59-", k.Group.Lines[0].Row)}
		b.Related = func(context.Context, *ent.Tx) ([]uint32, error) { return []uint32{1}, nil }
		b.Issuer = func(ctx context.Context, tx *ent.Tx, _ roles.AccountSnapshot) (HireIssuer, error) {
			f := &fakeHireTx{db: &fakeHires{issues: k.Group.Lines[0].Row}, key: k}
			return &atomicIssuer59{fakeHireTx: f, tx: tx, fail: fail}, nil
		}
		return b, nil
	}
	return port
}

// atomicIssuer59 复用原合成回执，数据库只保存用于判定事务成败的测试事实。
type atomicIssuer59 struct {
	*fakeHireTx         // 现有合成原单
	tx          *ent.Tx // 正在办理的数据库事务
	fail        bool    // 是否在写入后返回明确失败
}

// Current 读上个事务确实提交的回执，绝不在两个协程间共享发单状态。
func (i *atomicIssuer59) Current(ctx context.Context) (HireLock, error) {
	v, e := i.fakeHireTx.Current(ctx)
	if e != nil {
		return HireLock{}, e
	}
	row, e := i.tx.HcmEvent.Query().Where(hcmevent.ObjectKey(i.key.Group.Key)).Only(ctx)
	if ent.IsNotFound(e) {
		return v, nil
	}
	if e != nil {
		return HireLock{}, e
	}
	e = json.Unmarshal(row.Details, &v.Receipt)
	return v, e
}

// Issue 写入测试账号和同一命令回执，失败交由外层真实事务回滚。
func (i *atomicIssuer59) Issue(ctx context.Context, q HireOrder) (perstore.ImportReceipt, error) {
	r, e := i.fakeHireTx.Issue(ctx, q)
	if e != nil {
		return r, e
	}
	// 同批多份登记独立写入，测试账号按工作簿原行区分。
	row := i.key.Group.Lines[0].Row
	if e = i.tx.User.Create().SetID(uint32(row)).SetTenantID(1).SetUsername(fmt.Sprint("syn-atomic-59-", row)).SetStatus("NORMAL").Exec(ctx); e != nil {
		return r, e
	}
	if e = i.receipt(ctx, r); e != nil {
		return r, e
	}
	if i.fail {
		return r, errors.Join(ErrHireDeclined, roles.ErrInvalid)
	}
	return r, nil
}

// receipt 合成事件只存测试行引用，不存人员输入。
func (i *atomicIssuer59) receipt(ctx context.Context, r perstore.ImportReceipt) error {
	raw, e := json.Marshal(r)
	if e != nil {
		return e
	}
	k := r.Ref
	cmd, e := i.tx.HcmCommand.Create().SetTenantID(k.Tenant).SetBookID(k.Book).SetActorKey("合成经办").SetActionCode("PER_TEST_ISSUE").SetObjectKey(k.Key).
		SetRequestKey(k.Attempt).SetRequestDigest(k.Digest).SetTraceID("synthetic").SetOutcome("COMPLETED").SetResultRef("合成回执").Save(ctx)
	if e != nil {
		return e
	}
	return i.tx.HcmEvent.Create().SetTenantID(k.Tenant).SetBookID(k.Book).SetCommandID(cmd.ID).SetActorKey(cmd.ActorKey).
		SetObjectKey(k.Key).SetEventCode(cmd.ActionCode).SetDetails(raw).SetTraceID(cmd.TraceID).SetOutcome(cmd.Outcome).Exec(ctx)
}
