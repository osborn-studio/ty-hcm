// P64、P65 在真实公司与门店下核对全矩阵、差异、原因、通知和恢复沿用。
package server_test

import (
	"crypto/rand"
	"slices"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperfieldpolicy"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0013MatrixLifecycle 公司与单店隔离，恢复时取最新公司版。
func TestPER0013MatrixLifecycle(t *testing.T) {
	l := newFieldLab13(t)
	l.fixture.call(t, fieldsPath13+"read", object{"companyKey": "A"}, 403)
	l.reader.call(t, fieldsPath13+"read", object{"companyKey": "A"}, 403)
	l.appoint13(t)
	l.initMatrix13(t)
	// 乙店开放工资，甲店保持公司设置。
	q := form13(t, l.reader, 4002)
	matrixCells13(q, "storeView")["salary"] = "read"
	preview13(t, l.reader, q)
	save13(t, l.reader, q)
	l.verifySalary13(t, true)
	// 改公司设置不会冲掉店版，恢复沿用取最新公司值。
	l.changeCompany13(t)
	l.verifySalary13(t, true)
	l.restore13(t)
	l.verifySalary13(t, false)
	l.history13(t)
}

// form13 由真实前版生成请求，创建不伪造版本。
func form13(t *testing.T, f *fixture, org int) object {
	t.Helper()
	scope := object{"companyKey": "A"}
	if org > 0 {
		scope["orgId"] = org
	}
	old := f.call(t, fieldsPath13+"read", scope, 200)
	q := object{"scope": scope, "mode": "INDEPENDENT", "updateMask": "data,mode", "data": old["data"]}
	for _, key := range []string{"companyVersion", "storeVersion"} {
		if v, _ := old[key].(string); v != "" {
			q[key] = v
		}
	}
	return q
}

// matrixCells13 找到指定列，缺列不得当成隐藏。
func matrixCells13(q object, duty string) object {
	for _, row := range q["data"].([]any) {
		c := row.(object)
		if c["duty"] == duty {
			return c["cells"].(object)
		}
	}
	panic("缺职责")
}

// preview13 预览成功后回填凭证，写命令须另设请求号。
func preview13(t *testing.T, f *fixture, q object) object {
	t.Helper()
	p := f.call(t, fieldsPath13+"preview", q, 200)
	q["proof"], q["requestKey"], q["reason"] = p["proof"], rand.Text(), "合成资料设置"
	return p
}

// save13 断开响应后只重放原受理，异义冲突。
func save13(t *testing.T, f *fixture, q object) object {
	t.Helper()
	got := f.call(t, fieldsPath13+"save", q, 200)
	again := f.call(t, fieldsPath13+"save", q, 200)
	if got["commandId"] == "" || got["commandId"] != again["commandId"] {
		t.Fatal("受理号不唯一")
	}
	q["reason"] = "另一份原因"
	f.call(t, fieldsPath13+"save", q, 409)
	return got
}

// initMatrix13 首次提交初始公司值，拒绝没有原因的确认。
func (l *fieldLab13) initMatrix13(t *testing.T) {
	t.Helper()
	q := form13(t, l.reader, 0)
	preview13(t, l.reader, q)
	delete(q, "reason")
	l.reader.call(t, fieldsPath13+"save", q, 400)
	q["reason"] = "首次核准"
	if save13(t, l.reader, q)["companyVersion"] != "1" {
		t.Fatal("首版公司版本错误")
	}
}

// verifySalary13 仓储在事务提交后回读，观察授权范围。
func (l *fieldLab13) verifySalary13(t *testing.T, enabled bool) {
	t.Helper()
	db, ctx := l.db.Client, viewer.NewSystemViewerContext(t.Context())
	versions, err := perstore.LoadFieldVersions(ctx, db, 1, []string{"A"})
	ensure(t, err)
	for _, org := range []int64{4001, 4002} {
		v, ok := versions.Resolve("A", org)
		if !ok || v.Matrix.Allows("storeView", "salary", false) != (enabled && org == 4002) {
			t.Fatal("工资查看范围错误", org)
		}
	}
}

// changeCompany13 比较预览明确独立店和受影响店。
func (l *fieldLab13) changeCompany13(t *testing.T) {
	t.Helper()
	q := form13(t, l.checker, 0)
	matrixCells13(q, "storeView")["exitReason"] = "read"
	p := preview13(t, l.checker, q)
	if !slices.Contains(p["unchanged"].([]any), any(float64(4002))) || !slices.Contains(p["affected"].([]any), any(float64(4001))) {
		t.Fatal("未标出公司变更影响范围")
	}
	save13(t, l.checker, q)
}

// restore13 恢复本身升版本，有前版的请求不能覆盖新设置。
func (l *fieldLab13) restore13(t *testing.T) {
	t.Helper()
	q := form13(t, l.reader, 4002)
	delete(q, "data")
	q["mode"], q["updateMask"] = "INHERIT", "mode"
	p := preview13(t, l.reader, q)
	if len(p["differences"].([]any)) != 2 {
		t.Fatal("未复核最新公司设置")
	}
	got := save13(t, l.reader, q)
	if got["companyVersion"] != "2" || got["storeVersion"] != "2" {
		t.Fatal("版本错误")
	}
	q["requestKey"] = rand.Text()
	l.reader.call(t, fieldsPath13+"save", q, 409)
}

// history13 通知仅给同公司的其他负责人，修改记录能回查原因、差异及版本。
func (l *fieldLab13) history13(t *testing.T) {
	t.Helper()
	query := object{"scope": object{"companyKey": "A", "orgId": 4002}, "field": "salary", "duty": "storeView", "reason": "合成资料设置"}
	page := l.reader.call(t, fieldsPath13+"history", query, 200)
	if page["total"] != "2" || page["items"].([]any)[0].(object)["mode"] != "INHERIT" {
		t.Fatal("变更记录丢失")
	}
	// 对方看不到原因和设置详情。
	got := l.checker.call(t, fieldsPath13+"notices", object{"companyKey": "A"}, 200)
	if len(got) != 1 || len(got["changedAt"].([]any)) != 3 {
		t.Fatal("通知越界或漏记")
	}
	ctx, db := viewer.NewSystemViewerContext(t.Context()), l.db.Client
	if db.HcmEvent.Query().Where(hcmevent.EventCode("PER_FIELDS_SAVE")).CountX(ctx) != 4 ||
		db.HcmPerFieldPolicy.Query().Where(hcmperfieldpolicy.EndedAtIsNil()).CountX(ctx) != 2 {
		t.Fatal("新旧版本或审计异常")
	}
}
