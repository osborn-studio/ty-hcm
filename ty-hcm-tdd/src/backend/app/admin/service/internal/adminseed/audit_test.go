// 初始审计与版本：初始事件可回读操作者、证据引用和版本；审计失败或外层失败都不留残留。
package adminseed

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/data/ent/hook"
)

// wantEventCode 初始审计事件类型的契约值，测试独立钉住。
const wantEventCode = "ADMIN_INITIALIZED"

// auditRef 审计摘要中对一行管理数据的引用及其版本。
type auditRef struct {
	ID      int64  `json:"id"`      // 行标识
	Version int64  `json:"version"` // 写入时的版本
	Kind    string `json:"kind"`    // 范围类型，仅范围引用填写
	Key     string `json:"key"`     // 范围稳定键，仅范围引用填写
}

// auditDetails 初始审计事件的受限摘要，不含账号、凭据或业务数据。
type auditDetails struct {
	Evidence   string   `json:"evidence"`   // 批准依据
	BindingID  *int64   `json:"bindingId"`  // 当次人员关联，无绑定时为空
	Role       auditRef `json:"role"`       // 管理员预设
	Grant      auditRef `json:"grant"`      // 管理授权
	Assignment auditRef `json:"assignment"` // 初始分配
	Scope      auditRef `json:"scope"`      // 成员管理范围
}

// TestAdminSeedRecordsInitialization 初始事件记录操作者、证据引用和前后版本，同事务推进企业配置版本。
func TestAdminSeedRecordsInitialization(t *testing.T) {
	f := newFixture(t)
	in := f.input()
	id, err := f.seed(t, in, true)
	expect(t, err, nil)
	s := f.load(t, id)
	// 范围来源版本取自已核验的管理员预设版本。
	if want := fmt.Sprintf("adminseed:role:%d:v1", in.RoleID); s.scope.SourceVersion != want {
		t.Fatalf("来源版本 %s，预期 %s", s.scope.SourceVersion, want)
	}
	e := initialEvent(t, f, in, id)
	// 操作者由账号、成员和身份代次组成，证据引用保留在摘要。
	var d auditDetails
	decode(t, e.Details, &d)
	if e.ActorKey != fmt.Sprintf("%d/%d/1", in.UserID, in.MembershipID) || d.Evidence != in.Evidence || d.BindingID != nil {
		t.Fatalf("审计操作者或证据错误 %+v %+v", e, d)
	}
	checkAuditRefs(t, in, s, d)
	expectGuard(t, f, 2)
}

// TestAdminSeedOuterRollbackLeavesNothing 外层在初始化之后失败回滚时，账套、目录、授权、范围、审计和版本均无残留。
func TestAdminSeedOuterRollbackLeavesNothing(t *testing.T) {
	f := newFixture(t)
	_, err := f.seed(t, f.input(), false)
	expect(t, err, nil)
	// 回滚后不得留下任何写入，控制行版本也不得推进。
	expectEmpty(t, f.residue(t))
	expectGuard(t, f, 1)
}

// TestAdminSeedAuditFailureIsReported 关键审计写不进库时初始化必须报错，回滚后无任何残留。
func TestAdminSeedAuditFailureIsReported(t *testing.T) {
	f := newFixture(t)
	// 模拟事件表不可用。
	f.client.HcmEvent.Use(func(ent.Mutator) ent.Mutator {
		return hook.HcmEventFunc(func(context.Context, *ent.HcmEventMutation) (ent.Value, error) {
			return nil, errors.New("合成审计故障")
		})
	})
	_, err := f.seed(t, f.input(), true)
	if err == nil {
		t.Fatal("审计失败仍报告成功")
	}
	expectEmpty(t, f.residue(t))
	expectGuard(t, f, 1)
}

// initialEvent 回读该账套唯一的初始事件并核对固定字段和前后版本。
func initialEvent(t *testing.T, f *fixture, in Input, id int64) *ent.HcmEvent {
	t.Helper()
	ctx := sysContext(t)
	e, err := f.client.HcmEvent.Query().Where(hcmevent.TenantID(int64(in.TenantID)), hcmevent.EventCode(wantEventCode)).Only(ctx)
	expect(t, err, nil)
	// 初始化只产生一条事件。
	if n := f.client.HcmEvent.Query().CountX(ctx); n != 1 {
		t.Fatalf("事件数 %d，预期 1", n)
	}
	// 关联新账套、无写请求、成功结果，操作者不是被代理或执行身份。
	if e.BookID == nil || *e.BookID != id || e.CommandID != nil || e.ObjectKey != fmt.Sprintf("book:%d", id) ||
		e.Outcome != "COMPLETED" || e.TraceID == "" || len(e.TraceID) > 64 || e.ActingFor != nil || e.ExecutorKey != nil {
		t.Fatalf("初始事件错误 %+v", e)
	}
	// 事件前后版本对应企业配置版本推进一次。
	if e.PreviousVersion == nil || e.NewVersion == nil || *e.PreviousVersion != 1 || *e.NewVersion != 2 {
		t.Fatalf("事件版本错误 %+v", e)
	}
	return e
}

// checkAuditRefs 摘要引用回读到的同一组管理数据及其首版。
func checkAuditRefs(t *testing.T, in Input, s seeded, d auditDetails) {
	t.Helper()
	want := map[string]auditRef{
		"role":       {ID: int64(in.RoleID), Version: 1},
		"grant":      {ID: s.grant.ID, Version: s.grant.Version},
		"assignment": {ID: s.assignment.ID, Version: s.assignment.Version},
		"scope":      {ID: s.scope.ID, Version: s.scope.Version, Kind: "BOOK", Key: scopeKey(s)},
	}
	got := map[string]auditRef{"role": d.Role, "grant": d.Grant, "assignment": d.Assignment, "scope": d.Scope}
	// 逐个引用核对。
	for name, w := range want {
		// 每个引用都必须指向回读到的行。
		if got[name] != w {
			t.Fatalf("%s 引用错误 %+v，预期 %+v", name, got[name], w)
		}
	}
}

// expectGuard 核对企业配置控制行的当前版本。
func expectGuard(t *testing.T, f *fixture, want int64) {
	t.Helper()
	g := f.client.HcmTenantGuard.GetX(sysContext(t), int64(f.tenant.ID))
	// 授权、成员、范围及审计同事务推进版本。
	if g.Version != want {
		t.Fatalf("控制行版本 %d，预期 %d", g.Version, want)
	}
}
