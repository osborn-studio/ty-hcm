// 用独立 PostgreSQL 模式验证单笔直授，不依赖任何业务角色。
package directgrant

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/app/admin/service/internal/scopelimit"
	"go-wind-admin/pkg/entgo/viewer"
)

// fixture 隔离数据库和事务上下文。
type fixture struct {
	Context                 // 已经锁内核实的账号
	ctx     context.Context // 原业务上下文
	db      *ent.Client     // 隔离连接
	t       *testing.T      // 当前用例
}

// open 创建同一企业的管理员、已绑定成员和一个获准账套。
func open(t *testing.T) *fixture {
	t.Helper()
	dsn := os.Getenv("PLAT_TEST_DSN")
	if dsn == "" {
		t.Skip("需提供隔离 PostgreSQL")
	}
	ctx := viewer.NewSystemViewerContext(t.Context())
	db, err := localdb.OpenTest(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	if err = db.Prepare(ctx); err != nil {
		t.Fatal(err)
	}
	// 使用固定 UTC 时刻，对应企业当地五月一日。
	f := &fixture{ctx: ctx, db: db.Client, t: t}
	f.setup()
	return f
}

// setup 设置锁内的时间与已核准的身份。
func (f *fixture) setup() {
	f.Now = time.Date(2028, 4, 30, 17, 0, 0, 0, time.UTC)
	f.Zone = "Asia/Shanghai"
	f.Actor = roles.Actor{UserID: 1, MembershipID: 11, TenantID: 1, BookID: 1, Admin: true}
	f.Target, f.Membership, f.Binding = 2, 12, 9
	f.seed()
}

// seed 企业内只有两个活动账号，没有业务角色、授权或成员角色关联。
func (f *fixture) seed() {
	f.db.HcmBook.Create().SetID(1).SetTenantID(1).SetCode("a").SetName("账套甲").SetTimeZone(f.Zone).SetStatus("ENABLED").ExecX(f.ctx)
	f.db.User.Create().SetID(1).SetTenantID(1).SetUsername("admin").ExecX(f.ctx)
	f.db.User.Create().SetID(2).SetTenantID(1).SetUsername("staff").ExecX(f.ctx)
	f.db.Membership.Create().SetID(12).SetTenantID(1).SetUserID(2).SetStatus("ACTIVE").ExecX(f.ctx)
	f.db.HcmAccountEpoch.Create().SetID(2).ExecX(f.ctx)
	f.db.HcmPersonBinding.Create().SetID(9).SetUserID(2).SetPersonKey("staff").SetBoundAt(f.Now.Add(-time.Hour)).SetEvidenceRef("verified").ExecX(f.ctx)
	// 事项含流程、字段、状态及工资组约束，不从申请正文取得。
	p := &scopecatalog.Profile{Fields: map[string][]string{"pay": {"masked"}}, States: []string{"OPEN"}, Flow: "review", Node: "check"}
	items := []scopecatalog.Item{{ID: "read", Name: "考勤查看", Resource: "attendance", Action: "view", Profile: p,
		Objects: []scopecatalog.Object{{ID: "s", Name: "西店", Kind: "STORE", Key: "5", Group: "g1"}}}}
	f.Catalog = scopecatalog.Catalog{TenantID: 1, BookID: "1", Version: "approved", Items: items,
		Managers: []scopecatalog.Manager{{UserID: 1, PersonKey: "admin"}}}
}

// request 有效时刻包含起点，末个自然日按账套日历确定。
func (f *fixture) request() *api.DirectChange {
	return &api.DirectChange{UserId: 2, Action: "GRANT", ItemId: "read", ObjectId: "s", Reason: "独立核准", RequestKey: "test",
		GuardVersion: 1, Revision: "revision", Until: f.Now.Add(time.Hour).Format(time.RFC3339)}
}

// do 在外层提交或整体回滚，使用最新直授快照模拟服务锁内调用。
func (f *fixture) do(q *api.DirectChange, want error, commit bool) (*api.DirectImpact, *api.DirectReceipt) {
	f.t.Helper()
	tx, err := f.db.Tx(f.ctx)
	if err != nil {
		f.t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	f.Records = tx.HcmDirectGrant.Query().AllX(f.ctx)
	out, r, err := f.Change(f.ctx, tx, q)
	if !errors.Is(err, want) {
		f.t.Fatalf("错误为 %v，预期 %v", err, want)
	}
	if err == nil && commit {
		if err = tx.Commit(); err != nil {
			f.t.Fatal(err)
		}
	}
	return out, r
}

// TestGrant 完整条件同一笔写入，预览回滚不产生授权，也不依赖角色。
func TestGrant(t *testing.T) {
	f := open(t)
	q := f.request()
	preview, _ := f.do(q, nil, false)
	if preview.From != "" || preview.Affected != 1 || preview.Effect != "ALLOW" || preview.ItemName != "考勤查看" || preview.ObjectName != "西店" || f.db.HcmDirectGrant.Query().ExistX(f.ctx) {
		t.Fatal("预览不完整或提前落库")
	}
	f.Now = f.Now.Add(time.Second)
	_, receipt := f.do(q, nil, true)
	row := f.db.HcmDirectGrant.Query().OnlyX(f.ctx)
	if receipt.Id != row.ID || receipt.Version != 1 || row.AssignedBy != 1 || row.BindingID != 9 || row.MembershipID != 12 || row.UserID != 2 || row.GroupKey == nil || *row.GroupKey != "g1" {
		t.Fatal("人员或对象错配")
	}
	// 即时授权从确认时算起，不借用预览时间。
	if !row.ValidFrom.Equal(f.Now) || row.DateFrom.Format(time.DateOnly) != "2028-05-01" || !row.DateTo.Equal(row.DateFrom) {
		t.Fatal("生效日不符")
	}
	policy := &ent.HcmGrant{FieldPolicy: row.FieldPolicy, StateSet: row.StateSet, FlowAction: row.FlowAction, NodeCode: row.NodeCode}
	if !scopelimit.MatchesProfile(policy, f.Catalog.Items[0].Profile) || f.db.HcmAssignment.Query().ExistX(f.ctx) {
		t.Fatal("业务资料丢失或新建了角色分配")
	}
	f.verifyList(row, q)
}

// verifyList 回读个人原件的状态和原因。
func (f *fixture) verifyList(row *ent.HcmDirectGrant, q *api.DirectChange) {
	t := f.t
	t.Helper()
	f.Records = []*ent.HcmDirectGrant{row}
	list := f.List()
	if len(list) != 1 || list[0].Status != "ACTIVE" || list[0].Reason != q.Reason || list[0].DateTo != "2028-05-01" {
		t.Fatal("授权回读错误")
	}
}
