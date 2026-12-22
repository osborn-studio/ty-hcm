// 恢复只在本机独立的 PostgreSQL 临时模式验收，使用真实预设、目录、口令和登录判定。
package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/tx7do/go-utils/crypto"
	"go-wind-admin/app/admin/service/internal/accounts"
	"go-wind-admin/app/admin/service/internal/accountwrite"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmmemberscope"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/pkg/entgo/viewer"
	"golang.org/x/crypto/bcrypt"
)

// recoveryCase 初始管理人与新核准账号分离。
type recoveryCase struct {
	db       *localdb.Database // 独立模式
	ctx      context.Context   // 本机受控视图
	book     *ent.HcmBook      // 目标账套
	uid      uint32            // 恢复对象
	username string            // 受控登录名
	secret   string            // 随机生成且仅留在本测试的口令
}

// prepareRecovery 按真实首次初始化生成企业和平台管理目录。
func prepareRecovery(t *testing.T) *recoveryCase {
	t.Helper()
	f := &recoveryCase{db: freshDB(t), ctx: viewer.NewSystemViewerContext(t.Context()), username: rand.Text(), secret: rand.Text()}
	// 创建旧管理员和待核实普通账号。
	if err := bootstrap(f.ctx, f.db); err != nil {
		t.Fatal(err)
	}
	f.book = f.db.Client.HcmBook.Query().OnlyX(f.ctx)
	f.createCandidate(t)
	recoveryEnv(t)
	t.Setenv("PLAT_RECOVERY_TENANT_ID", fmt.Sprint(f.book.TenantID))
	t.Setenv("PLAT_RECOVERY_BOOK_ID", fmt.Sprint(f.book.ID))
	t.Setenv("PLAT_RECOVERY_USER_ID", fmt.Sprint(f.uid))
	f.approve(t)
	return f
}

// createCandidate 新建有效企业账号，但不给任何角色。
func (f *recoveryCase) createCandidate(t *testing.T) {
	t.Helper()
	hash := f.passwordHash(t)
	tx, err := f.db.Client.Tx(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup.Finish(tx.Rollback)
	// 使用平台开户逻辑创建凭据、主成员和版本。
	f.uid, err = accountwrite.Apply(f.ctx, tx, accountwrite.Input{Action: "CREATE", TenantID: uint32(f.book.TenantID),
		Username: f.username, Realname: "核验管理人", PasswordHash: string(hash), At: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

// passwordHash 生成仅供临时登录验收的摘要。
func (f *recoveryCase) passwordHash(t *testing.T) []byte {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte(f.secret), bcrypt.MinCost)
	if err != nil {
		t.Fatal("临时口令准备失败")
	}
	return hash
}

// approve 人员核验和账套转授目录均须匹配本次绑定。
func (f *recoveryCase) approve(t *testing.T) {
	t.Helper()
	key, ref := os.Getenv("PLAT_RECOVERY_PERSON_KEY"), rand.Text()
	f.db.Client.HcmPersonBinding.Create().SetUserID(int64(f.uid)).SetPersonKey(key).SetEvidenceRef(ref).SetBoundAt(time.Now()).SaveX(f.ctx)
	// 两份目录分别确认已核实的人员和获准管理该账套的账号。
	id, book := uint32(f.book.TenantID), fmt.Sprint(f.book.ID)
	recoveryFile(t, "PLAT_VERIFIED_PEOPLE_FILE", []accounts.Person{{TenantID: id, BookID: book, Name: "核验管理人", PersonKey: key, EvidenceRef: ref}})
	recoveryFile(t, "PLAT_SCOPE_CATALOG_FILE", []scopecatalog.Catalog{{TenantID: id, BookID: book, Version: "v1",
		Managers: []scopecatalog.Manager{{UserID: f.uid, PersonKey: key}}, Items: []scopecatalog.Item{}}})
}

// recoveryFile 测试临时目录由测试框架清理。
func recoveryFile(t *testing.T, key string, data any) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "approved.json")
	raw, err := json.Marshal(data)
	// 目录读不到时不能跳过核验。
	if err != nil || os.WriteFile(path, raw, 0600) != nil {
		t.Fatal("核准目录创建失败")
	}
	t.Setenv(key, path)
}

// expire 模拟原分配和范围已自然到期，可独立控制授权规则是否仍在有效期。
func (f *recoveryCase) expire(rule bool) {
	from, to := time.Now().Add(-48*time.Hour), time.Now().Add(-24*time.Hour)
	c := f.db.Client
	c.HcmAssignment.Update().SetValidFrom(from).SetValidUntil(to).SaveX(f.ctx)
	c.HcmMemberScope.Update().SetValidFrom(from).SetValidUntil(to).SaveX(f.ctx)
	// 仅在需要新修订的场景让管理规则一并到期。
	if rule {
		c.HcmGrant.Update().SetValidFrom(from).SetValidUntil(to).SaveX(f.ctx)
	}
}

// login 用底座密文口令获得令牌，按当前权限解析账号。
func (f *recoveryCase) login(t *testing.T, name, secret string) identity.Actor {
	t.Helper()
	key := rand.Text()[:16]
	raw, err := crypto.AesEncrypt([]byte(secret), []byte(key), []byte(key))
	if err != nil {
		t.Fatal("口令加密失败")
	}
	m := identity.New(f.db.Client, key)
	tok, err := m.Login(f.ctx, name, base64.StdEncoding.EncodeToString(raw))
	if err != nil {
		t.Fatal("登录失败", err)
	}
	// 登录只证明凭据有效，另行核对实际账套。
	a, err := m.Resolve(f.ctx, tok.Access)
	if err != nil {
		t.Fatal("解析失败", err)
	}
	return a
}

// TestRecoverExpiredRule 自然到期不会自动续权，只为已核准人员新建账套管理权。
func TestRecoverExpiredRule(t *testing.T) {
	f := prepareRecovery(t)
	f.expire(true)
	if f.login(t, f.username, f.secret).Admin {
		t.Fatal("核准目录本身授予了权限")
	}
	initial := f.db.Client.HcmGrant.Query().OnlyX(f.ctx)
	// 从显式本机运维路径执行一次。
	if err := recoverAdmin(f.ctx, f.db); err != nil {
		t.Fatal(err)
	}
	f.assertNewRevision(t, initial)
	f.assertLogin(t)
}

// assertLogin 恢复后的实际登录权限与原管理员独立。
func (f *recoveryCase) assertLogin(t *testing.T) {
	t.Helper()
	a := f.login(t, f.username, f.secret)
	if !a.Admin || a.BookID != f.book.ID || a.UserID != f.uid || len(a.Roles) != 1 || a.Roles[0] != "platform:admin" {
		t.Fatal("新恢复的账号无法登录目标账套或拥有额外角色")
	}
	// 旧授权和旧管理员均保持过期。
	if f.login(t, os.Getenv("PLAT_ADMIN"), os.Getenv("PLAT_PASSWORD")).Admin {
		t.Fatal("恢复了旧管理人的权限")
	}
}

// assertNewRevision 旧修订不可覆盖，账套先后两条管理授权相互独立。
func (f *recoveryCase) assertNewRevision(t *testing.T, initial *ent.HcmGrant) {
	t.Helper()
	c := f.db.Client
	old := c.HcmGrant.GetX(f.ctx, initial.ID)
	if old.Version != initial.Version || !old.ValidUntil.Equal(initial.ValidUntil) || old.Reason != initial.Reason {
		t.Fatal("原修订被改写")
	}
	g := c.HcmGrant.Query().Where(hcmgrant.RevisionNo(2)).OnlyX(f.ctx)
	sc := c.HcmMemberScope.Query().Where(hcmmemberscope.GrantID(g.ID)).OnlyX(f.ctx)
	a := c.HcmAssignment.GetX(f.ctx, sc.AssignmentID)
	// 分配必须固定到当前企业、成员和本次人员关联。
	member := c.Membership.Query().Where(membership.UserID(f.uid)).OnlyIDX(f.ctx)
	if a.BindingID == nil || *a.BindingID != c.HcmPersonBinding.Query().OnlyIDX(f.ctx) || a.MembershipID != int64(member) ||
		g.BookID != f.book.ID || sc.ScopeKind != "BOOK" || sc.ScopeKey != fmt.Sprint(f.book.ID) || sc.IncludeChildren || sc.GroupKey != nil ||
		sc.ValidUntil.UTC().Format(time.RFC3339) != os.Getenv("PLAT_RECOVERY_UNTIL") || !sc.ValidUntil.Equal(a.ValidUntil) {
		t.Fatal("新分配、期限或管理范围有误")
	}
}
