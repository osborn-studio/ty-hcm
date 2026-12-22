// 从启动入口核对管理账套初始化的事务边界，仅使用独立 PostgreSQL 模式。
package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"entgo.io/ent"
	"github.com/tx7do/go-utils/crypto"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/pkg/entgo/viewer"
)

// freshDB 准备受控验收环境，随机口令不打印。
func freshDB(t *testing.T) *localdb.Database {
	t.Helper()
	raw := os.Getenv("PLAT_TEST_DSN")
	// 未注入独立测试库时明确跳过，严禁使用开发库替代。
	if raw == "" {
		t.Skip("需要本机 plat_test")
	}
	db, err := localdb.OpenTest(t.Context(), raw)
	if err != nil {
		t.Fatal("连接隔离库失败")
	}
	t.Cleanup(db.Close)
	t.Setenv("PLAT_ADMIN", rand.Text())
	t.Setenv("PLAT_PASSWORD", rand.Text())
	t.Setenv("PLAT_BOOK_CODE", "LOCAL-01")
	t.Setenv("PLAT_BOOK_NAME", "验收企业管理账套")
	t.Setenv("PLAT_BOOK_ZONE", "Asia/Shanghai")
	t.Setenv("PLAT_ADMIN_UNTIL", time.Now().AddDate(0, 1, 0).UTC().Format(time.RFC3339))
	t.Setenv("PLAT_APPROVAL", rand.Text())
	return db
}

// TestBootstrapApproval 缺批复不得产生管理员或公司。
func TestBootstrapApproval(t *testing.T) {
	db := freshDB(t)
	t.Setenv("PLAT_APPROVAL", "")
	if err := bootstrap(t.Context(), db); err == nil {
		t.Fatal("未提供批准依据仍建立了管理关系")
	}
}

// TestBootstrapAtomic 扩展范围创建失败时回滚同事务的企业、成员和四个角色。
func TestBootstrapAtomic(t *testing.T) {
	db := freshDB(t)
	ctx := viewer.NewSystemViewerContext(t.Context())
	// 故意在事件写入时失败，不能留下部分初始化。
	called := failEvent(db)
	if err := bootstrap(ctx, db); err == nil {
		t.Fatal("未写初始审计仍被接受")
	}
	if !*called || db.Client.HcmBook.Query().ExistX(ctx) || db.Client.HcmGrant.Query().ExistX(ctx) || db.Client.HcmTenantGuard.Query().ExistX(ctx) {
		t.Fatal("未到达初始审计或存在授权残留")
	}
	if db.Client.Tenant.Query().CountX(ctx) != 0 || db.Client.User.Query().CountX(ctx) != 0 || db.Client.Role.Query().CountX(ctx) != 0 {
		t.Fatal("企业、账号或角色跨事务残留")
	}
}

// failEvent 只拦截此测试实例的审计写入。
func failEvent(db *localdb.Database) *bool {
	called := false
	db.Client.HcmEvent.Use(func(ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(context.Context, ent.Mutation) (ent.Value, error) {
			called = true
			return nil, errors.New("本次测试中止初始审计")
		})
	})
	return &called
}

// TestBootstrapBook 首个企业需要真实管理账套和授权依据，且不得重复引导。
func TestBootstrapBook(t *testing.T) {
	db := freshDB(t)
	ctx := viewer.NewSystemViewerContext(t.Context())
	// 引导只对隔离库执行一次。
	if err := bootstrap(ctx, db); err != nil {
		t.Fatal("初始化失败", err)
	}
	c := db.Client
	if c.HcmBook.Query().CountX(ctx) != 1 || c.HcmAssignment.Query().CountX(ctx) != 1 || c.HcmMemberScope.Query().CountX(ctx) != 1 {
		t.Fatal("缺少唯一的初始管理账套、分配或范围")
	}
	event := c.HcmEvent.Query().OnlyX(ctx)
	if event.EventCode != "ADMIN_INITIALIZED" || event.BookID == nil || *event.BookID != c.HcmBook.Query().OnlyIDX(ctx) {
		t.Fatal("缺少初始授权事件")
	}
	// 复跑不得产生额外的角色或管理授权。
	if err := bootstrap(ctx, db); err == nil || c.HcmGrant.Query().CountX(ctx) != 1 || c.Role.Query().CountX(ctx) != 4 {
		t.Fatal("重复初始化覆盖了既有配置")
	}
}

// TestBootstrapLogin 用真实初始化路径生成身份，核对授权读取与创建契约。
func TestBootstrapLogin(t *testing.T) {
	db := freshDB(t)
	ctx := viewer.NewSystemViewerContext(t.Context())
	if err := bootstrap(ctx, db); err != nil {
		t.Fatal("引导失败", err)
	}
	key := rand.Text()[:16]
	raw, err := crypto.AesEncrypt([]byte(os.Getenv("PLAT_PASSWORD")), []byte(key), []byte(key))
	if err != nil {
		t.Fatal("测试数据加密失败")
	}
	manager := identity.New(db.Client, key)
	tok, err := manager.Login(ctx, os.Getenv("PLAT_ADMIN"), base64.StdEncoding.EncodeToString(raw))
	if err != nil {
		t.Fatal("初始管理员无法登录")
	}
	a, err := manager.Resolve(ctx, tok.Access)
	// 使用真实预设、目录、分配和成员范围，不能靠合成夹具放行。
	if err != nil || !a.Admin || a.BookID != db.Client.HcmBook.Query().OnlyIDX(ctx) || a.Epoch <= 0 {
		t.Fatal("初始范围未被实际身份判定识别")
	}
}

// TestBootstrapInput 不能擅自选择账套、有效期或时区。
func TestBootstrapInput(t *testing.T) {
	for _, key := range []string{"PLAT_BOOK_CODE", "PLAT_BOOK_NAME", "PLAT_BOOK_ZONE", "PLAT_ADMIN_UNTIL"} {
		t.Run(key, func(t *testing.T) {
			db := freshDB(t)
			t.Setenv(key, "")
			if err := bootstrap(t.Context(), db); err == nil {
				t.Fatal("缺失初始授权条件仍通过")
			}
		})
	}
}

// TestBootstrapCalendar 选择当前自然日与 UTC 不同的账套，核实跨日和精确零点。
func TestBootstrapCalendar(t *testing.T) {
	db := freshDB(t)
	ctx := viewer.NewSystemViewerContext(t.Context())
	loc := oppositeDay(t)
	now := time.Now().In(loc)
	until := time.Date(now.Year(), now.Month(), now.Day()+3, 0, 0, 0, 0, loc)
	t.Setenv("PLAT_BOOK_ZONE", loc.String())
	t.Setenv("PLAT_ADMIN_UNTIL", until.UTC().Format(time.RFC3339))
	if err := bootstrap(ctx, db); err != nil {
		t.Fatal("初始化跨时区账套失败", err)
	}
	s := db.Client.HcmMemberScope.Query().OnlyX(ctx)
	// 数据库 date 字段采用当地日历，结束零点之前的一天才是最后一个有效日。
	if s.DateFrom.Format(time.DateOnly) != s.ValidFrom.In(loc).Format(time.DateOnly) || s.DateTo.Format(time.DateOnly) != until.AddDate(0, 0, -1).Format(time.DateOnly) {
		t.Fatal("管理范围业务日期未按账套当地日历计算")
	}
}

// TestBootstrapInvalidName 不允许创建与后续登录规则不符的管理员。
func TestBootstrapInvalidName(t *testing.T) {
	for _, name := range []string{" admin", "admin ", strings.Repeat("a", 129)} {
		db := freshDB(t)
		t.Setenv("PLAT_ADMIN", name)
		if err := bootstrap(t.Context(), db); err == nil {
			t.Error("创建了登录入口会拒绝的管理员")
		}
	}
}

// oppositeDay 只在时区边界测试中选用与 UTC 日期相邻的账套日历。
func oppositeDay(t *testing.T) *time.Location {
	t.Helper()
	zone := "Pacific/Kiritimati"
	if time.Now().UTC().Hour() < 11 {
		zone = "Etc/GMT+12"
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		t.Fatal(err)
	}
	return loc
}
