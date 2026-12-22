// 同一核准同时开通、同名异号与后续独立客户的隔离验收。
package provision

import (
	"context"
	"crypto/rand"
	"errors"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmbookorg"
)

// outcome 两个独立调用分别持有回执，比较时不输出凭据。
type outcome struct {
	row Receipt // 开通结果
	err error   // 受控错误
}

// TestConcurrentProvision 并发开通单体企业只能得到同一回执，不能重复建立根、角色或首管。
func TestConcurrentProvision(t *testing.T) {
	ctx, db := isolated(t)
	in := approved()
	in.Kind = "SINGLE"
	start, done := make(chan struct{}), make(chan outcome, 2)
	// 同时放行两次独立的申请，不预置任何租户或全局目录。
	run := func() {
		<-start
		row, err := Apply(ctx, db, in)
		done <- outcome{row, err}
	}
	go run()
	go run()
	close(start)
	x, y := <-done, <-done
	if x.err != nil || y.err != nil || x.row != y.row || db.Tenant.Query().CountX(ctx) != 1 || db.OrgUnit.Query().CountX(ctx) != 1 {
		t.Fatal("并发申请没有回读同一笔已开通记录")
	}
	verifySingle(t, db.HcmBookOrg.Query().Where(hcmbookorg.BookID(x.row.InitialBookID)).OnlyX(ctx), x.row)
}

// TestIndependentCustomers 名称和稳定编号任一冲突时不得另建，同一登录名也不能落到另一企业。
func TestIndependentCustomers(t *testing.T) {
	ctx, db := isolated(t)
	in := approved()
	first, err := Apply(ctx, db, in)
	if err != nil {
		t.Fatal(err)
	}
	next := approved()
	next.CustomerKey, next.Username = "corp-two", "other_admin"
	if _, err = Apply(ctx, db, next); !errors.Is(err, ErrReview) {
		t.Fatal("同名异号没有待核")
	}
	next.Name, next.Username = "独立开通演练", in.Username
	if _, err = Apply(ctx, db, next); !errors.Is(err, ErrReview) {
		t.Fatal("跨企业登录名被复用")
	}
	next.Username, next.RequestKey = "second_admin", rand.Text()
	verifyIndependent(t, first, otherCustomer(t, ctx, db, next))
}

// verifySingle 单体只创建根及长期主核算映射，不随首管失效而停止核算。
func verifySingle(t *testing.T, m *ent.HcmBookOrg, r Receipt) {
	t.Helper()
	if m.Purpose != "PRIMARY" || m.Business != "HR" || m.OrgID != r.RootOrgID || m.ValidUntil != nil || !m.IncludeChildren {
		t.Fatal("单体初始组织映射不完整")
	}
}

// otherCustomer 再次开通另一企业，首次冲突不应留下任何部分结果。
func otherCustomer(t *testing.T, ctx context.Context, db *ent.Client, in Input) Receipt {
	t.Helper()
	r, err := Apply(ctx, db, in)
	if err != nil || db.Tenant.Query().CountX(ctx) != 2 || db.Role.Query().CountX(ctx) != 8 || db.User.Query().CountX(ctx) != 2 {
		t.Fatalf("多个独立客户开通错误 %v", err)
	}
	return r
}

// verifyIndependent 同名冲突解决后，两套企业各自拥有独立身份与核算编号。
func verifyIndependent(t *testing.T, first, next Receipt) {
	t.Helper()
	if next.TenantID == first.TenantID || next.InitialBookID == first.InitialBookID ||
		next.RootOrgID == first.RootOrgID || next.AdminUserID == first.AdminUserID {
		t.Fatal("独立客户共享业务标识")
	}
}
