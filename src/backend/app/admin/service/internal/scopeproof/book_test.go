// 账套的可办资格与成员本人实际可见范围保持一致。
package scopeproof

import (
	"encoding/json"
	"os"
	"strconv"
	"testing"

	"go-wind-admin/app/admin/service/internal/scopecatalog"
)

// choices 用本人数据查询和候选查询分别核对业务资格。
func (f *fixture) choices(want int) {
	f.t.Helper()
	books, err := BusinessBooks(f.ctx, f.db, f.key)
	if err != nil || len(books) != want {
		f.t.Fatalf("候选期望 %d，实际 %v %v", want, books, err)
	}
}

// TestBookNoActivity 上限、空范围、全部被拒和已撤销均不产生候选。
func TestBookNoActivity(t *testing.T) {
	f := setup(t)
	f.catalog("v1")
	g := f.grant(f.role)
	f.choices(0)
	f.put(f.assignment, g, f.role).SetScopeKind("STORE").SetScopeKey("st1").SetGroupKey("w1").ExecX(f.ctx)
	f.choices(1)
	f.deny(f.role)
	f.choices(0)
	// 新增未被拒绝的有效对象再撤销绑定。
	f.put(f.assignment, g, f.role).SetScopeKind("STORE").SetScopeKey("st2").SetGroupKey("w2").ExecX(f.ctx)
	f.choices(1)
	f.db.HcmPersonBinding.Update().SetEndedAt(f.key.At).ExecX(f.ctx)
	f.choices(0)
}

// secondCatalog 保留首个账套并使用相同事项及版本，刻意验证隔离。
func (f *fixture) secondCatalog(second int64) {
	f.t.Helper()
	file := os.Getenv("PLAT_SCOPE_CATALOG_FILE")
	raw, err := os.ReadFile(file)
	if err != nil {
		f.t.Fatal(err)
	}
	var cats []scopecatalog.Catalog
	if err = json.Unmarshal(raw, &cats); err != nil {
		f.t.Fatal(err)
	}
	next := cats[0]
	next.BookID = strconv.FormatInt(second, 10)
	f.writeCatalogs(file, append(cats, next))
}

// writeCatalogs 测试专用临时目录，不覆盖部署资料。
func (f *fixture) writeCatalogs(file string, cats []scopecatalog.Catalog) {
	f.t.Helper()
	raw, err := json.Marshal(cats)
	if err != nil {
		f.t.Fatal(err)
	}
	if err = os.WriteFile(file, raw, 0600); err != nil {
		f.t.Fatal(err)
	}
}

// TestBookBusiness 相同角色分布在两个账套，仅回读所选账套真实范围。
func TestBookBusiness(t *testing.T) {
	f := withScope(t)
	first := f.book
	f.book = f.db.HcmBook.Create().SetTenantID(int64(f.key.TenantID)).SetCode("C").SetName("乙账套").
		SetTimeZone("Asia/Shanghai").SetStatus("ENABLED").SaveX(f.ctx).ID
	a := f.newAssignment(f.book, f.role)
	f.secondCatalog(f.book)
	g := f.grant(f.role)
	f.choices(1)
	f.put(a, g, f.role).SetScopeKind("STORE").SetScopeKey("st2").SetGroupKey("w2").ExecX(f.ctx)
	f.choices(2)
	f.expect(0)
	f.checkBoth(first)
}

// checkBoth 在多候选时仅本人已经选定的账套可见。
func (f *fixture) checkBoth(first int64) {
	f.t.Helper()
	f.key.BookID = first
	if f.expect(1)[0].ObjectID != "east" {
		f.t.Fatal("首账套串读")
	}
	f.key.BookID = f.book
	if f.expect(1)[0].ObjectID != "west" {
		f.t.Fatal("次账套串读")
	}
	f.key.BookID++
	f.expect(0)
}

// TestBookOnlyDeny 仅存在拒绝项时即使落有范围记录也不能产生候选。
func TestBookOnlyDeny(t *testing.T) {
	f := withScope(t)
	granted := f.db.HcmGrant.Query().OnlyIDX(f.ctx)
	f.deny(f.role)
	f.db.HcmGrant.UpdateOneID(granted).SetRevokedAt(f.key.At).ExecX(f.ctx)
	f.choices(0)
	f.expect(0)
}
