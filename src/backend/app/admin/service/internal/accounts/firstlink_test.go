// 隔离 PostgreSQL 验证锁内复核及写入后的管理覆盖完整性。
package accounts

import (
	"context"
	"crypto/rand"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopetest"
	"go-wind-admin/pkg/entgo/viewer"
)

// requireLinkSetup 验收前提任何一步失败均终止。
func requireLinkSetup(t *testing.T, err error) {
	t.Helper()
	// 只输出合成数据的错误。
	if err != nil {
		t.Fatal(err)
	}
}

// initialAdmin 只在专用测试库的独立模式中建立单个初始管理人。
func initialAdmin(t *testing.T) (*ent.Client, roles.Actor) {
	t.Helper()
	dsn := os.Getenv("PLAT_TEST_DSN")
	// 未指定隔离库时不接触本地开发数据。
	if dsn == "" {
		t.Skip("未配置隔离库")
	}
	db, err := localdb.OpenTest(t.Context(), dsn)
	requireLinkSetup(t, err)
	t.Cleanup(db.Close)
	requireLinkSetup(t, db.Prepare(t.Context()))
	// 授权只用于测试前提，实际办理仍须经过完整服务事务。
	a, err := db.Account(t.Context(), "operator", rand.Text())
	requireLinkSetup(t, err)
	requireLinkSetup(t, roles.New(db.Client).EnsurePresets(t.Context(), a.TenantID))
	requireLinkSetup(t, db.BindAdmin(t.Context(), a))
	book := scopetest.Grant(t, db.Client, scopetest.Principal{Tenant: a.TenantID, User: a.UserID, Member: a.MembershipID})
	return db.Client, roles.Actor{BookID: book, TenantID: a.TenantID, UserID: a.UserID, MembershipID: a.MembershipID, Admin: true, Epoch: 1}
}

// linkPreview 两个目录均确认同一企业、账套及管理人。
func linkPreview(t *testing.T, s *Store, a roles.Actor) Confirm {
	t.Helper()
	putPeople(t, fmt.Sprintf(`[{"tenantId":%d,"bookId":"%d","personKey":"me","name":"初始管理员","evidenceRef":"proof"}]`, a.TenantID, a.BookID))
	data := fmt.Sprintf(`[{"tenantId":%d,"bookId":"%d","managers":[{"userId":%d,"personKey":"me"}],"version":"1"}]`, a.TenantID, a.BookID, a.UserID)
	file := filepath.Join(t.TempDir(), "catalog.json")
	requireLinkSetup(t, os.WriteFile(file, []byte(data), 0600))
	t.Setenv("PLAT_SCOPE_CATALOG_FILE", file)
	// 预览必须被接受，以便实际触发事务末尾的复查。
	in := Change{ID: a.UserID, ExpectedVersion: a.Epoch, PersonKey: "me", Action: "BIND", RequestKey: rand.Text(), Reason: "首次核准本人"}
	_, ticket, err := s.Preview(t.Context(), a, in, "")
	requireLinkSetup(t, err)
	return Confirm{ID: a.UserID, Action: in.Action, RequestKey: in.RequestKey, Ticket: ticket}
}

// TestFirstLinkCoverageRollback 模拟持久化时误缩短未来时段，必须整单回滚。
func TestFirstLinkCoverageRollback(t *testing.T) {
	db, a := initialAdmin(t)
	s := New(roles.New(db), nil)
	cmd := linkPreview(t, s, a)
	db.HcmAssignment.Use(shortenLinkWindow)
	// 当前仍可管理不能代替未来所有时段完整保留。
	if _, err := s.Change(t.Context(), a, cmd); err != ErrLastAdmin {
		t.Fatalf("写入后未发现管理空缺，结果 %v", err)
	}
	ctx := viewer.NewSystemViewerContext(t.Context())
	// 不能留下新身份、部分分配、已推进的版本或错误的审计记录。
	if db.HcmPersonBinding.Query().ExistX(ctx) || db.HcmAssignment.Query().OnlyX(ctx).BindingID != nil ||
		db.HcmAccountEpoch.Query().OnlyX(ctx).Version != 1 || db.HcmTenantGuard.Query().OnlyX(ctx).Version != 1 ||
		db.HcmCommand.Query().ExistX(ctx) || db.HcmEvent.Query().ExistX(ctx) {
		t.Fatal("管理时段缩短后仍提交了部分办理结果")
	}
}

// shortenLinkWindow 仅在挂入实际关联的写入中模拟意外截短。
func shortenLinkWindow(next ent.Mutator) ent.Mutator {
	return ent.MutateFunc(func(ctx context.Context, mutation ent.Mutation) (ent.Value, error) {
		change := mutation.(*ent.HcmAssignmentMutation)
		// 缩短后当前仍有管理权限，必须比较未来区间才能发现。
		if _, set := change.BindingID(); set {
			change.SetValidUntil(time.Now().Add(time.Hour))
		}
		return next.Mutate(ctx, mutation)
	})
}

// TestFirstLinkPreviewDrift 确认不能直接沿用期限已经改变的预览，即使配置版本遗漏推进。
func TestFirstLinkPreviewDrift(t *testing.T) {
	db, a := initialAdmin(t)
	s := New(roles.New(db), nil)
	cmd := linkPreview(t, s, a)
	ctx := viewer.NewSystemViewerContext(t.Context())
	// 仅缩短当前成员范围，保留分配、当前管理资格和企业版本。
	db.HcmMemberScope.Update().SetValidUntil(time.Now().Add(time.Hour)).ExecX(ctx)
	if _, err := s.Change(t.Context(), a, cmd); err != ErrConflict {
		t.Fatalf("已变更覆盖期限的预览仍可使用，结果 %v", err)
	}
	// 重新预览按实际剩余期限成功办理，不得续期。
	fresh := linkPreview(t, s, a)
	if _, err := s.Change(t.Context(), a, fresh); err != nil {
		t.Fatalf("重新核对后不能关联本人，结果 %v", err)
	}
}
