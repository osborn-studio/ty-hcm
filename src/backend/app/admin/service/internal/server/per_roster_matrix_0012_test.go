// 真实已登记的公司版、单店独立版和恢复版统一约束名册、详情及单独备注。
package server_test

import (
	"crypto/rand"
	"encoding/json/v2"
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	fp "go-wind-admin/app/admin/service/internal/data/ent/hcmperfieldpolicy"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/pkg/entgo/viewer"
)

// matrixRecord12 只给合成公司换资料版，不改变员工、审批、授权或企业水位。
type matrixRecord12 struct {
	store  int64           // 零为公司，非零为真实平台门店。
	mode   string          // 恢复沿用时仍登记一版。
	fields per.FieldMatrix // 完整五列。
}

// seedMatrix12 沿用已有合成自然人和企业成员，独立记录一次测试配置命令。
func seedMatrix12(t *testing.T, a *approvalEnv, company string) *ent.HcmPerFieldPolicy {
	t.Helper()
	return (matrixRecord12{0, "INDEPENDENT", per.InitialFieldMatrix()}).saveFor(t, a, company)
}

// save 结束旧版并发布下一版，真实外键同时核对成员、绑定和命令。
func (m matrixRecord12) save(t *testing.T, a *approvalEnv) *ent.HcmPerFieldPolicy {
	t.Helper()
	return m.saveFor(t, a, "co1")
}

// saveFor 两家合成公司的初始版分别存证，不能借用另一家的版本或受理号。
func (m matrixRecord12) saveFor(t *testing.T, a *approvalEnv, company string) *ent.HcmPerFieldPolicy {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	// 同一个人键可由前台开户与经办别名各有一条有效绑定，沿用最早一条即可登记配置版本。
	binding := db.HcmPersonBinding.Query().Where(hcmpersonbinding.PersonKey("m1"), hcmpersonbinding.EndedAtIsNil()).
		Order(ent.Asc(hcmpersonbinding.FieldID)).FirstX(ctx)
	member := db.Membership.Query().Where(membership.UserID(uint32(binding.UserID)), membership.TenantID(1)).OnlyIDX(ctx)
	key := rand.Text()
	cmd := db.HcmCommand.Create().SetTenantID(1).SetBookID(a.book.ID).SetActorKey(binding.PersonKey).SetActionCode("PER_TEST_MATRIX").
		SetObjectKey(company).SetRequestKey(key).SetRequestDigest(strings.Repeat("a", 64)).SetTraceID(key).SetOutcome("COMPLETED").SetResultRef("fields").SaveX(ctx)
	raw, err := json.Marshal(m.fields)
	ensure(t, err)
	// 当前公司与单店各自升版。
	edition := m.end(t, db, company)
	q := db.HcmPerFieldPolicy.Create().SetTenantID(1).SetCompanyKey(company).SetEdition(edition).SetMode(m.mode).SetMatrix(raw).
		SetMemberID(int64(member)).SetBindingID(binding.ID).SetActorKey(binding.PersonKey).SetCommandID(cmd.ID)
	if m.store != 0 {
		q.SetOrgID(m.store)
	}
	return q.SaveX(ctx)
}

// end 合成夹具每次只关闭同一个作用范围的当前版。
func (m matrixRecord12) end(t *testing.T, db *ent.Client, company string) int64 {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	pred := fp.OrgIDIsNil()
	if m.store != 0 {
		pred = fp.OrgID(m.store)
	}
	// 与真实门店共用同一个空值区分规则。
	row, err := db.HcmPerFieldPolicy.Query().Where(fp.TenantID(1), fp.CompanyKey(company), pred, fp.EndedAtIsNil()).Only(ctx)
	if ent.IsNotFound(err) {
		return 1
	}
	ensure(t, err)
	row.Update().SetEndedAt(time.Now().UTC()).ExecX(ctx)
	return row.Edition + 1
}

// TestPER0012MatrixCompany 缺少公司基线不能用初始值放行，其他公司或单店也不能补。
func TestPER0012MatrixCompany(t *testing.T) {
	a, q, _ := fieldRoster(t, "handle")
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	db.HcmPerFieldPolicy.Update().Where(fp.OrgIDIsNil(), fp.EndedAtIsNil()).SetEndedAt(time.Now().UTC()).ExecX(ctx)
	(matrixRecord12{4001, "INDEPENDENT", per.InitialFieldMatrix()}).save(t, a)
	fieldClosed(t, a.checker.call(t, rosterPath+"list", q, 403))
}

// TestPER0012MatrixProjection 业务事实不变时，换版也必须使旧页与行键失效。
func TestPER0012MatrixProjection(t *testing.T) {
	a, q, _ := fieldRoster(t, "handle")
	page := rosterQuery(t, a.checker, q)
	row := oneRoster(t, page)
	if row["payGroup"] != "pay1" {
		t.Fatal("公司初始版没有工资组")
	}
	m := matrixRecord12{4001, "INDEPENDENT", per.InitialFieldMatrix()}
	m.fields["handle"]["payGroup"] = "none"
	m.save(t, a)
	// 此时企业水位、员工版本和目录授予都没有变化。
	q["snapshot"] = page["snapshot"]
	fieldClosed(t, a.checker.call(t, rosterPath+"detail", object{"query": q, "key": row["key"]}, 409))
	delete(q, "snapshot")
	first := oneRoster(t, rosterQuery(t, a.checker, q))
	if first["payGroup"] != "" || first["key"] == row["key"] {
		t.Fatal("关列后仍能读取或使用旧行键")
	}
	matrixQueries12(t, a, q)
	matrixInheritance12(t, a, q)
}

// matrixQueries12 无权列的筛选和排序在有员工和空日期都不能查询。
func matrixQueries12(t *testing.T, a *approvalEnv, q object) {
	t.Helper()
	day, err := time.Parse(time.DateOnly, q["day"].(string))
	ensure(t, err)
	for _, d := range []any{q["day"], day.AddDate(0, 0, -1).Format(time.DateOnly)} {
		for _, v := range []object{{"day": d, "orderBy": "payGroup"}, {"day": d, "payGroup": "pay1"}} {
			fieldClosed(t, a.checker.call(t, rosterPath+"list", v, 403))
		}
	}
}

// matrixInheritance12 单店独立不跟公司改变，恢复后立即换成公司的现行版。
func matrixInheritance12(t *testing.T, a *approvalEnv, q object) {
	t.Helper()
	current := matrixRecord12{0, "INDEPENDENT", per.InitialFieldMatrix()}
	current.fields["handle"]["status"] = "none"
	current.save(t, a)
	row := oneRoster(t, rosterQuery(t, a.checker, q))
	if row["payGroup"] != "" || row["status"] == "" {
		t.Fatal("独立门店跟随公司换版")
	}
	// 恢复时故意保留与公司版不同的旧内容，用当前公司值作对照。
	(matrixRecord12{4001, "INHERIT", per.InitialFieldMatrix()}).save(t, a)
	restored := oneRoster(t, rosterQuery(t, a.checker, q))
	if restored["payGroup"] != "pay1" || restored["status"] != "" || restored["key"] == row["key"] {
		t.Fatal("没有恢复公司现行版")
	}
}

// TestPER0012MatrixNote 有查看和独立备注授权，资料版降为只看后仍不能写。
func TestPER0012MatrixNote(t *testing.T) {
	a, spec := liveRoster(t)
	in := noteInput(t, a, spec["arrivalDate"])
	v := matrixRecord12{4001, "INDEPENDENT", per.InitialFieldMatrix()}
	v.fields["handle"]["note"] = "read"
	v.save(t, a)
	fieldClosed(t, a.reader.call(t, rosterPath+"note", in, 403))
	current := noteInput(t, a, spec["arrivalDate"])
	fieldClosed(t, a.reader.call(t, rosterPath+"note", current, 403))
	if a.db.Client.HcmPerPerson.Query().OnlyX(viewer.NewSystemViewerContext(t.Context())).Version != 1 {
		t.Fatal("未获准的备注已写入")
	}
}

// TestPER0012MatrixEmployers 同一门店、同一人有两份雇佣，按每份的真实雇主重新查版。
func TestPER0012MatrixEmployers(t *testing.T) {
	a, spec := liveRoster(t)
	secondOrigin(t, a, "co2")
	spec["company"], spec["sourceKey"], spec["payor"], spec["legal"] = "co2", "row-b", "co2", "co2"
	out := freeReady(t, a, spec, "unit2")
	approvalConfirm(t, a.reader, entryAction(out, "DISPATCH"))
	q := object{"day": spec["arrivalDate"], "grain": "EMPLOYMENT"}
	if sizeOf(rosterQuery(t, a.reader, q)["items"]) != 2 {
		t.Fatal("两家合成雇主的授权准备不完整")
	}
	// 只关二公司的管理列，排序和人数均不能继续纳入该行。
	m := matrixRecord12{4001, "INDEPENDENT", per.InitialFieldMatrix()}
	m.fields["handle"]["payGroup"] = "none"
	m.saveFor(t, a, "co2")
	q["orderBy"] = "payGroup"
	page := rosterQuery(t, a.reader, q)
	if oneRoster(t, page)["company"] != "co1" || page["employments"] != float64(1) {
		t.Fatal("借用另一家公司列权限排序")
	}
	// 旧版即使保留，二公司的基线失效后不能参与详情或筛选。
	m.store = 0
	m.end(t, a.db.Client, "co2")
	checkRosterHidden(t, a, spec)
}
