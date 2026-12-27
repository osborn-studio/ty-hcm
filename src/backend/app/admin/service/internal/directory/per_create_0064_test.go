// 新版名册受理在同一人员锁内先核请求号，再核文件额度、落原批占额。
package directory

import (
	"context"
	"errors"
	"testing"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/policy"
	"go-wind-admin/app/admin/service/internal/roles"
)

// start64 实际请求、命令、文件和原批均在人员锁内核验。
func start64(t *testing.T, db *ent.Client, f *exportTrial, key string) (*api.PersonnelExportReply, error) {
	t.Helper()
	install64(t, db, f)
	a := roles.Actor{TenantID: 1, BookID: 2, UserID: 1, MembershipID: 1, SelectionEnabled: true, Choice: selectedBook60(2)}
	var reply *api.PersonnelExportReply
	op := roles.AccountOperation{Write: true}
	op.Run = func(ctx context.Context, tx *ent.Tx, s roles.AccountSnapshot) error {
		x := &rosterSession{workSession: &workSession{ctx: ctx, Editor: roles.Editor{Actor: a, Tx: tx, AccountSnapshot: s}}}
		x.access = personnelRead{q: policy.Request{Tenant: 1, Actor: "合成人甲"}, db: tx.Client()}
		f.grant.Quota.Now = s.Now
		var e error
		// 受理阶段也从人员事务核原人、观察日和字段范围。
		access := (&file64{trial: f}).access()
		reply, e = x.receiveDaily(access, DailyOrder{ID: key, Export: f.request}, x.dailyCheck(access))
		return e
	}
	e := roles.New(db).WithWork(t.Context(), a, op)
	return reply, e
}

// TestPER0064CreateQuota 同号同意图重复不占额，同范围换号不能重复，十份后仍可回查。
func TestPER0064CreateQuota(t *testing.T) {
	ctx, db := data60(t)
	db.HcmPersonBinding.Create().SetID(1).SetUserID(1).SetPersonKey("合成人甲").SetEvidenceRef("合成").SetBoundAt(time.Now().Add(-time.Hour)).ExecX(ctx)
	f := trialExport(t)
	first, e := start64(t, db, f, "daily-1")
	if e != nil || first.State != "RECEIVED" {
		t.Fatal("未收", e)
	}
	if _, e = start64(t, db, f, "daily-2"); !errors.Is(e, roles.ErrConflict) {
		t.Fatal("重复范围", e)
	}
	// 其余已受理批次填满窗口，原号仍应回到同一份任务。
	more64(ctx, db)
	checkLimit64(t, db, f)
	again, e := start64(t, db, f, "daily-1")
	if e != nil || again.BatchId != first.BatchId || db.HcmPerBatch.Query().CountX(ctx) != 10 {
		t.Fatal("同号重放占额", e)
	}
	f.request.Fields = []string{"name"}
	if _, e = start64(t, db, f, "daily-1"); !errors.Is(e, roles.ErrConflict) {
		t.Fatal("同号改意图", e)
	}
}

// checkLimit64 超过十份须同时给出一分钟内的重试时间。
func checkLimit64(t *testing.T, db *ent.Client, f *exportTrial) {
	t.Helper()
	if _, e := start64(t, db, f, "daily-3"); e == nil {
		t.Fatal("未限频")
	} else if wait, ok := ExportWait(e); !ok || wait <= 0 || wait > time.Minute {
		t.Fatal("重试时间", e)
	}
}

// more64 以其余已受理任务填满同人同账套窗口。
func more64(ctx context.Context, db *ent.Client) {
	for id := int64(2); id <= 10; id++ {
		batch64(ctx, db, id)
	}
}

// TestPER0064DailyScope 页面、排序和列顺序不产生新范围，筛选或查询日变化必须独立。
func TestPER0064DailyScope(t *testing.T) {
	f := trialExport(t)
	base := f.request.scope()
	f.request.Query.Snapshot = "新快照"
	f.request.Query.OrderBy = "staffNo"
	f.request.Query.Page = 3
	f.request.Fields = []string{"phone", "staffNo"}
	if f.request.scope() != base {
		t.Fatal("重复计算范围")
	}
	f.request.Query.Filters = map[string]string{"store": "甲"}
	if f.request.scope() == base {
		t.Fatal("混用新条件")
	}
}

// TestPER0064CreateIdentity 受理依据不得借另一人的导出资格，同号回读仍须检查撤权。
func TestPER0064CreateIdentity(t *testing.T) {
	ctx, db := data60(t)
	db.HcmPersonBinding.Create().SetID(1).SetUserID(1).SetPersonKey("合成人甲").SetEvidenceRef("合成").SetBoundAt(time.Now().Add(-time.Hour)).ExecX(ctx)
	f := trialExport(t)
	f.grant.Quota.Person = "合成人乙"
	if _, e := start64(t, db, f, "daily-identity"); !errors.Is(e, roles.ErrForbidden) {
		t.Error("串用身份", e)
	}
	// 恢复原人的额度后，再单独验证撤权对重放的影响。
	f.grant.Quota.Person = "合成人甲"
	if _, e := start64(t, db, f, "daily-identity"); e != nil {
		t.Fatal(e)
	}
	f.deny = "CREATE"
	if _, e := start64(t, db, f, "daily-identity"); !errors.Is(e, roles.ErrForbidden) {
		t.Error("撤权后仍会返回", e)
	}
}
