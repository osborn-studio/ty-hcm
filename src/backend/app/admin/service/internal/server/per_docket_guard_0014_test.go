// 真实 0011 保护目录仅安装到本例 OpenTest 创建的随机模式，绝不改变公共连接或写入开关。
package server_test

import (
	"crypto/rand"
	"database/sql"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/lib/pq"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/data/migrations"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// guardDB14 按合成账套的实际模式打开独立连接，清理责任仍属于原测试。
func guardDB14(t *testing.T, f *fixture) (*sql.DB, string) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	// 有几个账套时也只取一行。
	schema, err := f.db.Client.HcmBook.Query().Limit(1).Aggregate(func(*entsql.Selector) string { return "current_schema()" }).String(ctx)
	ensure(t, err)
	u, err := url.Parse(os.Getenv("PLAT_TEST_DSN"))
	ensure(t, err)
	if u.Hostname() != "127.0.0.1" || u.Path != "/plat_test" || !strings.HasPrefix(schema, "plat_") {
		t.Fatal("仅限随机回环测试模式")
	}
	// 新池不得借其他用例的默认搜索路径。
	args := u.Query()
	args.Set("search_path", schema)
	u.RawQuery = args.Encode()
	db, err := sql.Open("postgres", u.String())
	ensure(t, err)
	t.Cleanup(func() { ensure(t, db.Close()) })
	return db, schema
}

// guardFence14 只创建和删除本例模拟的已停用旧写入人，安装人及目标从测试数据库回读。
func guardFence14(t *testing.T, db *sql.DB, schema string) migrations.PERFence {
	t.Helper()
	var actual, installer string
	ensure(t, db.QueryRowContext(t.Context(), "SELECT current_schema(), session_user").Scan(&actual, &installer))
	if schema != actual {
		t.Fatal("连接模式与测试用例不一致")
	}
	role := "retired_" + strings.ToLower(rand.Text())
	_, err := db.ExecContext(t.Context(), "CREATE ROLE "+pq.QuoteIdentifier(role)+" NOLOGIN")
	ensure(t, err)
	// 仅删除上述新建的测试角色。
	t.Cleanup(func() {
		_, err := db.Exec("DROP ROLE " + pq.QuoteIdentifier(role))
		ensure(t, err)
	})
	return migrations.PERFence{Version: "0011", Installer: installer, Retired: []string{role}, Frozen: true}
}

// guardDocket14 通过现有迁移入口整组安装，不执行选择性的测试替身 DDL。
func guardDocket14(t *testing.T, f *fixture) {
	t.Helper()
	db, schema := guardDB14(t, f)
	ctx := t.Context()
	before, err := f.db.PERInventory(ctx)
	ensure(t, err)
	restored, err := migrations.CapturePER(ctx, db)
	ensure(t, err)
	// 仅模拟隔离模式的部署许可，目标版本不从待测数据库推导。
	p := migrations.PERPermit{Database: "plat_test", Schema: schema, Expires: time.Now().Add(time.Minute).Unix(),
		Before: before, Restored: restored, Fence: guardFence14(t, db, schema), Created: before.Fingerprint, Installed: migrations.PERGuardFingerprint()}
	ensure(t, migrations.PreparePER(ctx, db, p, func() error { t.Fatal("误入兼容扩展"); return nil }))
	after, err := f.db.PERInventory(ctx)
	ensure(t, err)
	if after.Stage != "0011" || after.Fingerprint != p.Installed {
		t.Fatal("保护目录不匹配")
	}
}

// TestPER0014LegacySource 同一原始来源在切换后只保留历史引用，新建按来源不可见拒绝。
func TestPER0014LegacySource(t *testing.T) {
	a := rosterFixture(t)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	source := db.HcmPerPolicy.Query().Where(hcmperpolicy.Kind("APPROVAL"), hcmperpolicy.PolicyKey("row-a"))
	old := source.Clone().Where(perstore.PolicyForUse()).OnlyX(ctx)
	if old.State != "LEGACY" || old.MakerBindingID != nil || old.CheckerBindingID != nil {
		t.Fatal("原来源应为无双人核准的旧版")
	}
	// 安装完整保护后原号还在，条件查询不再选中它。
	guardDocket14(t, a.fixture)
	if source.Clone().OnlyIDX(ctx) != old.ID || source.Clone().Where(perstore.PolicyForUse()).ExistX(ctx) {
		t.Fatal("切换改变了原号或仍允许旧来源供新写")
	}
	got := a.reader.call(t, draftPath+"create", draftCreate(), 404)
	if got["reason"] != "PER_NOT_FOUND" || got["message"] != "未找到可访问记录" || db.HcmRevision.Query().ExistX(ctx) {
		t.Fatal("旧来源不应建稿，拒绝原因须与不可见记录相同")
	}
}

// confirmSources14 把旧夹具补成有真实双人绑定和决定时刻的核准来源。
func confirmSources14(t *testing.T, a *approvalEnv) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	bindings := a.db.Client.HcmPersonBinding.Query().Where(hcmpersonbinding.PersonKeyIn("m1", "m2"), hcmpersonbinding.EndedAtIsNil()).AllX(ctx)
	if len(bindings) != 2 {
		t.Fatal("缺少独立核准人")
	}
	byPerson := map[string]int64{}
	for _, row := range bindings {
		byPerson[row.PersonKey] = row.ID
	}
	// 此处只创建建稿查到的两份来源，其他历史规则不改。
	rows := a.db.Client.HcmPerPolicy.Query().Where(hcmperpolicy.State("LEGACY"), hcmperpolicy.Or(
		hcmperpolicy.And(hcmperpolicy.Kind("APPROVAL"), hcmperpolicy.PolicyKey("row-a")),
		hcmperpolicy.And(hcmperpolicy.Kind("MATCH"), hcmperpolicy.PolicyKey("check")))).AllX(ctx)
	if len(rows) != 2 || byPerson["m1"] == 0 || byPerson["m2"] == 0 {
		t.Fatal("建稿须有两份旧来源和独立核准人")
	}
	confirmVersions14(t, a.db.Client, rows, byPerson)
}

// confirmVersions14 夹具通过真实约束同事务收口旧版并确认后继。
func confirmVersions14(t *testing.T, db *ent.Client, rows []*ent.HcmPerPolicy, byPerson map[string]int64) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	ensure(t, roles.AttemptTransaction(ctx, db, func(tx *ent.Tx) error {
		for _, row := range rows {
			from := row.ValidFrom.AddDate(0, 0, 1)
			next := tx.HcmPerPolicy.Create().SetTenantID(row.TenantID).SetKind(row.Kind).SetPolicyKey(row.PolicyKey).
				SetRevisionNo(row.RevisionNo + 1).SetValidFrom(from).SetApprovalRef(row.ApprovalRef).SetDigest(row.Digest).SetSpec(row.Spec).
				SetState("REQUESTED").SetMakerBindingID(byPerson["m1"]).SaveX(ctx)
			tx.HcmPerPolicy.UpdateOne(row).SetValidUntil(from).SetClosedBy(next.ID).AddVersion(1).ExecX(ctx)
			tx.HcmPerPolicy.UpdateOne(next).SetState("CONFIRMED").SetCheckerBindingID(byPerson["m2"]).SetDecisionAt(time.Now()).AddVersion(1).ExecX(ctx)
		}
		return nil
	}).Err)
}

// draftCreate14 新写只选择刚核准的第二版，不直接改原草稿或受理断言。
func draftCreate14() object {
	q := draftCreate()
	q["sourceVersion"] = "2"
	return q
}

// TestPER0014Guard 整组保护下仍可保存未送草稿，不提前立受理和占用。
func TestPER0014Guard(t *testing.T) {
	a := rosterFixture(t)
	a.db.Client.OrgUnit.Create().SetID(4001).SetTenantID(1).SetCode("S1").SetName("一店").SetType("DIVISION").ExecX(viewer.NewSystemViewerContext(t.Context()))
	guardDocket14(t, a.fixture)
	confirmSources14(t, a)
	a.reader.call(t, draftPath+"create", draftCreate14(), 200)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	if db.HcmRevision.Query().OnlyX(ctx).ApprovalState != "DRAFT" || db.HcmPerExclusion.Query().ExistX(ctx) || db.HcmPerClaim.Query().ExistX(ctx) {
		t.Fatal("保存草稿提前立了在办或来源")
	}
}
