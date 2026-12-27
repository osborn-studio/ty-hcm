// 公司版沿用范围跨主核算账套，单店及个人授权仍以实际业务账套为界。
package server_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmbookorg"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperfieldpolicy"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/pkg/entgo/viewer"
)

// secondBook13 把一店主核算与原核验授权一起移到另一本账，保留二店和原登录不变。
func (l *fieldLab13) secondBook13(t *testing.T) int64 {
	t.Helper()
	db, ctx := l.db.Client, viewer.NewSystemViewerContext(t.Context())
	cat, err := scopecatalog.Load(1, l.book.ID)
	ensure(t, err)
	b := db.HcmBook.Create().SetTenantID(1).SetCode("other").SetName("另账").SetStatus("ENABLED").SetTimeZone(l.book.TimeZone).SaveX(ctx)
	other := cat
	other.BookID = fmt.Sprint(b.ID)
	// 两个账套各有独立的合成目录，唯一直授跟随业务账套。
	raw, err := json.Marshal([]scopecatalog.Catalog{cat, other})
	ensure(t, err)
	file := filepath.Join(t.TempDir(), "fields.json")
	ensure(t, os.WriteFile(file, raw, 0600))
	t.Setenv("PLAT_SCOPE_CATALOG_FILE", file)
	link := db.HcmBookOrg.Query().Where(hcmbookorg.OrgID(4001), hcmbookorg.Business("HR"), hcmbookorg.Purpose("PRIMARY")).OnlyX(ctx)
	db.HcmBookOrg.UpdateOne(link).SetBookID(b.ID).ExecX(ctx)
	l.moveVerify13(t, b.ID)
	return b.ID
}

// moveVerify13 仅变更核验直授所属的账套，成员、绑定、字段和门店均不变。
func (l *fieldLab13) moveVerify13(t *testing.T, book int64) {
	t.Helper()
	db, ctx := l.db.Client, viewer.NewSystemViewerContext(t.Context())
	g := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.verify")).OnlyX(ctx)
	db.HcmDirectGrant.UpdateOne(g).SetBookID(book).ExecX(ctx)
}

// TestPER0013CompanyBooks 公司版预览及确认须绑定其它账套的在办与可办理人。
func TestPER0013CompanyBooks(t *testing.T) {
	l := newFieldLab13(t)
	l.appoint13(t)
	l.initMatrix13(t)
	book := l.secondBook13(t)
	l.reader.call(t, fieldsPath13+"read", object{"companyKey": "A", "orgId": 4001}, 404)
	q := form13(t, l.reader, 0)
	matrixCells13(q, "storeView")["salary"] = "read"
	p := preview13(t, l.reader, q)
	if !slices.Contains(p["affected"].([]any), any(float64(4001))) || !slices.Contains(p["affected"].([]any), any(float64(4002))) {
		t.Error("公司版遗漏另账沿用门店")
	}
	// 新登记使旧预览失效，且不能产生额外公司版。
	l.waitingIn13(t, book)
	t.Run("过期", func(t *testing.T) { l.reader.call(t, fieldsPath13+"save", q, 409) })
	l.verifyCompany13(t)
	// 还原业务账套的授权并重取预览，未妨碍核验的公司改动应能保存。
	l.moveVerify13(t, book)
	q = form13(t, l.reader, 0)
	matrixCells13(q, "storeView")["salary"] = "read"
	preview13(t, l.reader, q)
	save13(t, l.reader, q)
}

// verifyCompany13 核验中的唯一原经办必须保留本账套的写权，失权时不能借用另一账套。
func (l *fieldLab13) verifyCompany13(t *testing.T) {
	t.Helper()
	q := form13(t, l.reader, 0)
	matrixCells13(q, "handle")["verification"] = "read"
	if p := preview13(t, l.reader, q); p["inProgress"] != float64(1) || p["blocked"] != float64(1) {
		t.Error("漏报他账核验受阻")
	}
	t.Run("受阻", func(t *testing.T) { l.reader.call(t, fieldsPath13+"save", q, 409) })
	ctx := viewer.NewSystemViewerContext(t.Context())
	if l.db.Client.HcmPerFieldPolicy.Query().Where(hcmperfieldpolicy.OrgIDIsNil()).CountX(ctx) != 1 {
		t.Error("过期或受阻仍写入新公司版")
	}
	// 未撤权时应有一人合格，只改授权账套即须拦住。
	q = form13(t, l.reader, 0)
	matrixCells13(q, "storeView")["exitReason"] = "read"
	if p := preview13(t, l.reader, q); p["eligible"] != float64(1) || p["blocked"] == float64(1) {
		t.Error("未使用核验所在账套的真实授权")
	}
	l.moveVerify13(t, l.book.ID)
	l.reader.call(t, fieldsPath13+"save", q, 409)
}

// TestPER0013OtherBookIndependent 另一主账的独立店仍列为未变，不能阻断公司更新。
func TestPER0013OtherBookIndependent(t *testing.T) {
	l := newFieldLab13(t)
	l.appoint13(t)
	l.initMatrix13(t)
	q := form13(t, l.reader, 4001)
	matrixCells13(q, "storeView")["salary"] = "read"
	preview13(t, l.reader, q)
	save13(t, l.reader, q)
	// 独立店的在办不用公司版核验，单店不能操作另一账套。
	l.waitingIn13(t, l.secondBook13(t))
	q = form13(t, l.reader, 0)
	matrixCells13(q, "handle")["verification"] = "read"
	p := preview13(t, l.reader, q)
	same, _ := p["unchanged"].([]any)
	if !slices.Contains(same, any(float64(4001))) || p["inProgress"] == float64(1) {
		t.Fatal("独立店范围或在办统计错误")
	}
	save13(t, l.reader, q)
}

// TestPER0013BookGap 主核算关系缺损时，不能把仍沿用公司版的门店当成空集。
func TestPER0013BookGap(t *testing.T) {
	l := newFieldLab13(t)
	l.appoint13(t)
	l.initMatrix13(t)
	l.waiting13(t)
	ctx := viewer.NewSystemViewerContext(t.Context())
	// 保留二店有效主账，确保已获权的负责人仍能读取公司版。
	l.db.Client.HcmBookOrg.Delete().Where(hcmbookorg.OrgID(4001), hcmbookorg.Purpose("PRIMARY")).ExecX(ctx)
	q := form13(t, l.reader, 0)
	matrixCells13(q, "handle")["verification"] = "read"
	l.reader.call(t, fieldsPath13+"preview", q, 409)
}
