// 用户编辑在独立 PostgreSQL 模式使用真实企业开通、角色上限和人员绑定。
package allocation

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	// 测试按真实选账时的角色、目录与命令关系核验。
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/role"
	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/app/admin/service/internal/provision"
	"go-wind-admin/app/admin/service/internal/rolepolicy"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/pkg/entgo/viewer"
)

// editorFixture 测试通过外层事务决定预览回滚与正式提交。
type editorFixture struct {
	t             *testing.T      // 当前测试
	ctx           context.Context // 管理上下文
	db            *ent.Client     // 独立测试模式
	q             EditorQuery     // 编辑器输入
	first, second uint32          // 两个不同上限的业务角色
}

// editorDB 创建测试专有模式，不接入本机服务。
func editorDB(t *testing.T, ctx context.Context) *ent.Client {
	t.Helper()
	dsn := os.Getenv("PLAT_TEST_DSN")
	if dsn == "" {
		t.Skip("未提供隔离测试库")
	}
	db, err := localdb.OpenTest(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	if err = db.Prepare(ctx); err != nil {
		t.Fatal(err)
	}
	return db.Client
}

// prepareEditor 准备首管和两个已启用的角色上限。
func prepareEditor(t *testing.T) *editorFixture {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	db := editorDB(t, ctx)
	at := time.Now().UTC().Truncate(time.Minute)
	r, err := provision.Apply(ctx, db, provision.Input{CustomerKey: "editor", Name: "编辑测试企业", Kind: "GROUP", TimeZone: "Asia/Shanghai",
		BookCode: "GROUP", BookName: "集团总账套", Username: "editor_admin", AdminName: "首管", Password: rand.Text(),
		PersonKey: "original", From: at.Add(-time.Hour), Until: at.Add(24 * time.Hour), RequestKey: rand.Text(), Operator: "operator", Evidence: "approval"})
	if err != nil {
		t.Fatal(err)
	}
	// 外层管理权限已由真实开通产生。
	a := roles.Actor{Admin: true, RequireShared: true, TenantID: uint32(r.TenantID), BookID: r.InitialBookID, UserID: uint32(r.AdminUserID),
		MembershipID: db.Membership.Query().OnlyIDX(ctx), Epoch: db.HcmAccountEpoch.GetX(ctx, r.AdminUserID).Version}
	guard := db.HcmTenantGuard.GetX(ctx, r.TenantID).Version
	f := &editorFixture{t: t, ctx: ctx, db: db, q: EditorQuery{Actor: a, At: at.Add(time.Minute), Guard: guard, NewIdentity: true}}
	f.catalog()
	f.setupLimits()
	return f
}

// catalog 两个角色业务事项一致，对象上限各不相同。
func (f *editorFixture) catalog() {
	f.t.Helper()
	a := f.q.Actor
	stores := []scopecatalog.Object{{ID: "east", Kind: "STORE", Key: "1", Name: "东店"}, {ID: "west", Kind: "STORE", Key: "2", Name: "西店"}}
	cat := scopecatalog.Catalog{TenantID: a.TenantID, BookID: strconv.FormatInt(a.BookID, 10), Version: "v1",
		Managers: []scopecatalog.Manager{{UserID: a.UserID, PersonKey: "original"}},
		Items:    []scopecatalog.Item{{ID: "view", Resource: "roster", Action: "view", Name: "查看排班", Objects: stores}}}
	data, err := json.Marshal([]scopecatalog.Catalog{cat})
	if err != nil {
		f.t.Fatal(err)
	}
	// 核准文件只对本次测试可见。
	path := filepath.Join(f.t.TempDir(), "editor.json")
	if err = os.WriteFile(path, data, 0600); err != nil {
		f.t.Fatal(err)
	}
	f.t.Setenv("PLAT_SCOPE_CATALOG_FILE", path)
}

// setupLimits 按真实业务模板下发东西两个不同门店的角色上限。
func (f *editorFixture) setupLimits() {
	f.t.Helper()
	tx, err := f.db.Tx(f.ctx)
	if err != nil {
		f.t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	f.first = f.limit(tx, "hcm:hr", "east")
	f.second = f.limit(tx, "hcm:employee", "west")
	if err = tx.Commit(); err != nil {
		f.t.Fatal(err)
	}
}

// limit 在本次选账发布单一角色的模板。
func (f *editorFixture) limit(tx *ent.Tx, code, object string) uint32 {
	f.t.Helper()
	a := f.q.Actor
	id := tx.Role.Query().Where(role.Code(code)).OnlyIDX(f.ctx)
	q := rolepolicy.Query{TenantID: a.TenantID, UserID: a.UserID, RoleID: id, BookIDs: []int64{a.BookID}, At: f.q.At, Reason: "核准门店"}
	rules := []rolepolicy.Rule{{BookID: a.BookID, ItemID: "view", ObjectIDs: []string{object}, Until: q.At.Add(12 * time.Hour), SourceVersion: "v1"}}
	if err := rolepolicy.Apply(f.ctx, tx, q, rules); err != nil {
		f.t.Fatal(err)
	}
	return id
}

// target 每次回滚后重建同一人员，数据库分配不同的临时编号。
func (f *editorFixture) target() *ent.Tx {
	f.t.Helper()
	// 测试取消后仍由夹具回滚尚未结束的编辑事务。
	tx, err := f.db.Tx(context.WithoutCancel(f.ctx))
	if err != nil {
		f.t.Fatal(err)
	}
	f.t.Cleanup(func() {
		// 重建目标前已显式回滚的事务会返回 ErrTxDone。
		if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
			f.t.Error(err)
		}
	})
	tenant := f.q.Actor.TenantID
	id := tx.User.Create().SetTenantID(tenant).SetUsername("editor_target").SetRealname("编辑人员").SetStatus("NORMAL").SaveX(f.ctx).ID
	tx.Membership.Create().SetUserID(id).SetTenantID(tenant).SetStatus("ACTIVE").ExecX(f.ctx)
	tx.HcmAccountEpoch.Create().SetID(int64(id)).ExecX(f.ctx)
	tx.HcmPersonBinding.Create().SetUserID(int64(id)).SetPersonKey("staff").SetBoundAt(f.q.At).SetEvidenceRef("source").ExecX(f.ctx)
	f.q.UserID = id
	return tx
}

// inputs 两个角色共用请求键，截止固定不随确认时刻推移。
func (f *editorFixture) inputs() []*api.AllocationInput {
	until := moment(f.q.At.Truncate(time.Hour).Add(4 * time.Hour))
	pick := func(id uint32, store string) *api.AllocationInput {
		return &api.AllocationInput{GuardVersion: f.q.Guard, UserId: f.q.UserID, RoleId: id, SourceVersion: "v1",
			RequestKey: "batch-request", Reason: "核准排班", Action: "ASSIGN", Until: until,
			Choices: []*api.ScopeChoice{{ItemId: "view", ObjectIds: []string{store}}}}
	}
	return []*api.AllocationInput{pick(f.first, "east"), pick(f.second, "west")}
}

// TestEditorBatch 两条命令与授权同时回滚，试算编号重分配不影响确认摘要。
func TestEditorBatch(t *testing.T) {
	f := prepareEditor(t)
	tx := f.target()
	impacts, sum, err := ApplyEditor(f.ctx, tx, f.q, f.inputs())
	if err != nil || sum == "" || len(impacts) != 2 {
		t.Fatal("未返回完整授权预览", err)
	}
	old := f.q.UserID
	if err = tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	// 不同取时和临时编号下确认相同意图。
	f.q.At = f.q.At.Add(time.Second)
	tx = f.target()
	if old == f.q.UserID {
		t.Fatal("未产生不同临时账号")
	}
	_, next, err := ApplyEditor(f.ctx, tx, f.q, f.inputs())
	if err != nil || next != sum {
		t.Fatal("相同核准依据因临时标识改变", err)
	}
}
