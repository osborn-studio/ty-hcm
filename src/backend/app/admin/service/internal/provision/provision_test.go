// 开通验收仅在专用 PostgreSQL 的随机模式中进行，所有业务参数均为合成样本。
package provision

import (
	"context"
	"crypto/rand"
	"os"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/pkg/entgo/viewer"
)

// isolated 打开当前测试专用的空结构，结束时由 OpenTest 回收。
func isolated(t *testing.T) (context.Context, *ent.Client) {
	t.Helper()
	dsn := os.Getenv("PLAT_TEST_DSN")
	if dsn == "" {
		t.Skip("未提供隔离库")
	}
	ctx := viewer.NewSystemViewerContext(t.Context())
	db, err := localdb.OpenTest(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	if err := db.Prepare(ctx); err != nil {
		t.Fatal(err)
	}
	return ctx, db.Client
}

// approved 以独立核准身份和开通申请建立首个管理范围。
func approved() Input {
	at := time.Now().UTC().Truncate(time.Second)
	return Input{CustomerKey: "corp-one", Name: "开通演练", Kind: "GROUP", TimeZone: "Asia/Shanghai",
		BookCode: "initial", BookName: "初始账套", Username: "first_admin", AdminName: "首管演练",
		Password: rand.Text(), PersonKey: "confirmed-person", From: at.Add(-time.Hour), Until: at.Add(24 * time.Hour),
		RequestKey: rand.Text(), Operator: "opening", Evidence: "approved-opening"}
}

// TestInitialGroup 新申请与原号重试必须得到完全相同的回执且只开通一套资源。
func TestInitialGroup(t *testing.T) {
	ctx, db := isolated(t)
	in := approved()
	first, err := Apply(ctx, db, in)
	if err != nil {
		t.Fatal(err)
	}
	again, err := Apply(ctx, db, in)
	if err != nil || first != again || first.State != "ACTIVE" {
		t.Fatalf("首次或重试未取得一致的开通回执 %v", err)
	}
	// 按实际记录验证客户、组织、账套、映射、四个角色和首管。
	if db.HcmProvision.Query().CountX(ctx) != 1 || db.Tenant.Query().CountX(ctx) != 1 ||
		db.OrgUnit.Query().CountX(ctx) != 1 || db.HcmBook.Query().CountX(ctx) != 1 ||
		db.HcmBookOrg.Query().OnlyX(ctx).Purpose != "SUMMARY" || db.Role.Query().CountX(ctx) != 4 ||
		db.User.Query().CountX(ctx) != 1 || db.HcmAssignment.Query().CountX(ctx) != 1 {
		t.Fatal("企业底账不完整或重复")
	}
}

// TestMappingStart 账套映射从核准的起点生效，不从点确认的那一刻算。否则开通当天录不了任何规则。
func TestMappingStart(t *testing.T) {
	ctx, db := isolated(t)
	in := approved()
	in.Kind, in.From = "SINGLE", in.From.Add(-48*time.Hour)
	if _, err := Apply(ctx, db, in); err != nil {
		t.Fatal(err)
	}
	if got := db.HcmBookOrg.Query().OnlyX(ctx); !got.ValidFrom.Equal(in.From) || got.ValidUntil != nil {
		t.Fatalf("映射起点 %v 与核准的 %v 不同", got.ValidFrom, in.From)
	}
}

// TestCompatibleUnverified 兼容结构还没有正式保护，开通时不能写授权来源验收记录。
func TestCompatibleUnverified(t *testing.T) {
	ctx, db := isolated(t)
	r, err := Apply(ctx, db, approved())
	if err != nil {
		t.Fatal(err)
	}
	if n := db.HcmEvent.Query().Where(hcmevent.TenantID(r.TenantID), hcmevent.EventCode("PER_GRANTS_VERIFIED")).CountX(ctx); n != 0 {
		t.Fatalf("兼容结构写了 %d 条验收记录", n)
	}
}
