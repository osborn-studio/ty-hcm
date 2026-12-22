// 通过既有组织 HTTP 路由验证真实入职记录对改隶和停用的约束。
package server_test

import (
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
	"time"
)

// orgAppointment 直接写入合成核准修订及真实人事行，避免依赖人员页面。
func orgAppointment(t *testing.T, x *orgFixture, id any, day string) {
	t.Helper()
	db, ctx := x.db.Client, viewer.NewSystemViewerContext(t.Context())
	user := db.User.Create().SetTenantID(1).SetUsername("per-owner").SetRealname("人事经办").SetStatus("NORMAL").SaveX(ctx)
	db.HcmAccountEpoch.Create().SetID(int64(user.ID)).ExecX(ctx)
	db.HcmPersonBinding.Create().SetUserID(int64(user.ID)).SetPersonKey("per-owner").SetEvidenceRef("approved-owner").SetBoundAt(time.Now().Add(-time.Minute)).ExecX(ctx)
	m := &matchEnv{fixture: x.fixture, book: db.HcmBook.Query().OnlyX(ctx)}
	p := m.matchPerson(t, m.book.ID, "P0007", "c")
	from, err := time.Parse(time.DateOnly, day)
	ensure(t, err)
	// 复用原核准组织的独立事件作为合成行回查依据。
	r := perstore.OnboardRows{Tenant: 1, Book: m.book.ID, Revision: p.RevisionID, PersonID: p.ID, Day: from, OrgID: int64(id.(float64)), EventID: db.HcmEvent.Query().FirstIDX(ctx),
		Company: "co1", Relation: "full", Proof: "origin", Status: "REGULAR", StaffNo: "0007", EmploymentNo: "E1", Segment: "S1", Worksite: "A01",
		Zone: "Asia/Shanghai", Position: "post1", Share: "share1", FTE: "1", Quota: "quota1", Occupancy: "occ1", PayGroup: "pay1", Payor: "co1", Currency: "CNY"}
	tx, err := db.Tx(ctx)
	ensure(t, err)
	defer cleanup.Finish(tx.Rollback)
	_, _, err = r.Insert(ctx, tx)
	ensure(t, err)
	ensure(t, tx.Commit())
}

// structuralRequest 同一组织原先可以按核准件预览。
func structuralRequest(t *testing.T, x *orgFixture, id any, act string) object {
	t.Helper()
	c := x.create("测试门店", "A01")
	c["orgId"], c["action"], c["effectiveOn"] = id, act, x.tomorrow
	if act == "MOVE" {
		c["parentId"], c["brand"] = 3, "b"
	}
	x.source["facts"] = uxCheckedFacts()
	x.publish(t, c)
	req := x.application(t)
	x.call(t, orgPreview, req, 200)
	return req
}

// TestPEROnboardOrgGuard 当前和预约人事事实都不能被旧组织预览越过。
func TestPEROnboardOrgGuard(t *testing.T) {
	for _, act := range []string{"MOVE", "DISABLE"} {
		t.Run(act, func(t *testing.T) {
			x := orgScenario(t)
			id := x.open(t)
			req := structuralRequest(t, x, id, act)
			day := x.today
			if act == "DISABLE" {
				day = x.tomorrow
			}
			orgAppointment(t, x, id, day)
			// 原确认及重新预览都须识别新依赖。
			x.call(t, orgApply, req, 409)
			x.call(t, orgPreview, req, 409)
			if x.find(t, id, x.tomorrow)["pathName"] != "合成集团 / 品牌甲 / 测试门店" {
				t.Fatal("受阻组织仍发生写入")
			}
		})
	}
}
