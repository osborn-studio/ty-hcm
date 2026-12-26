// 真实入职只使用独立核准的企业、到岗和占用资料。
package server_test

import (
	"bytes"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/orgunit"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
	"time"
)

// onboardFixture 按现有原单核准本地执行服务和唯一的生效依据。
func onboardFixture(t *testing.T, a *approvalEnv) object {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	parent := db.OrgUnit.Query().Where(orgunit.Code("A")).OnlyIDX(ctx)
	org := db.OrgUnit.Create().SetID(4001).SetTenantID(1).SetParentID(parent).SetCode("S1").SetName("一店").SetType("DIVISION").SaveX(ctx).ID
	db.Position.Create().SetTenantID(1).SetOrgUnitID(org).SetCode("post1").SetName("合成店员").SetStatus("ON").ExecX(ctx)
	start := onboardTree(t, a)
	seedMatrix12(t, a, "co1")
	db.HcmBookOrg.Create().SetTenantID(1).SetBookID(a.book.ID).SetOrgID(int64(org)).SetPurpose("PRIMARY").SetBusiness("HR").
		SetValidFrom(start).SetEvidence("批准范围").ExecX(ctx)
	// 企业批准的独立人员编号序列。
	rule := a.policy(t, "NUMBER", "people", object{"series": "permanent", "prefix": "P", "width": 4, "company": "co1"})
	db.HcmPerCounter.Create().SetTenantID(a.book.TenantID).SetSeriesKey("permanent").SetNextValue(7).SetPolicyID(rule.ID).ExecX(ctx)
	return object{"orgId": fmt.Sprint(org), "bookId": fmt.Sprint(a.book.ID), "service": "PER_ENTRY", "authority": "LOCAL", "store": a.store, "company": "co1",
		"position": "post1", "quota": "quota1", "worksite": "S1", "relation": "full", "status": "PROBATION", "zone": a.book.TimeZone, "payGroup": "pay1",
		"operator": "store-manager", "legal": "co1", "declarant": "tax1", "center": "store-center", "calendar": "cal1", "ratio": "1",
		"payor": "co1", "currency": "CNY", "sourceKey": "row-a", "sourceVersion": "1", "attendance": "arrival-note", "arrivalState": "ARRIVED"}
}

// authorizeOnboard 只在审批完成后提供实际到岗和任职凭证。
func authorizeOnboard(t *testing.T, a *approvalEnv, spec object) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	row := db.HcmPerClaim.Query().OnlyX(ctx)
	rev := db.HcmRevision.GetX(ctx, row.RevisionID)
	seat := db.HcmPerSeat.Query().OnlyX(ctx)
	spec["arrivalDate"], spec["segmentNo"] = rev.BusinessDate.Format(time.DateOnly), seat.SegmentNo
	spec["revisionId"] = fmt.Sprint(rev.ID)
	a.policy(t, "APPROVAL", "entry-"+seat.SegmentNo, spec)
}

// TestPEROnboardAtomic 实际路由与新服务共享持久结果，人员不依赖账号。
func TestPEROnboardAtomic(t *testing.T) {
	a := onboardSetup(t)
	spec := onboardFixture(t, a)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	users := db.User.Query().CountX(ctx)
	out := executionReady(t, a)
	authorizeOnboard(t, a, spec)
	q := entryAction(out, "DISPATCH")
	got := approvalConfirm(t, a.reader, q)
	if got["execution"] != "APPLIED" {
		t.Fatal("到岗后未生效", got["execution"], got["issue"])
	}
	// 重新创建 HTTP 服务并按原请求查询。
	restartPersonnel(t, a.reader)
	again := a.reader.call(t, approvalPath+"change", q, 200)
	if again["execution"] != "APPLIED" || db.User.Query().CountX(ctx) != users {
		t.Fatal("重启未保留回执或创建了额外账号")
	}
	verifyOnboard(t, a)
}

// verifyOnboard 核对所有关键事实的关联和回执。
func verifyOnboard(t *testing.T, a *approvalEnv) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	p, e := db.HcmPerPerson.Query().OnlyX(ctx), db.HcmPerEmployment.Query().OnlyX(ctx)
	term, s := db.HcmPerTerm.Query().OnlyX(ctx), db.HcmPerSegment.Query().OnlyX(ctx)
	seat, r := db.HcmPerSeat.Query().OnlyX(ctx), db.HcmPerEffect.Query().OnlyX(ctx)
	if p.PersonNo != "P0007" || e.PersonID != p.ID || e.ID != s.EmploymentID || s.Kind != "PRIMARY" || term.EmploymentID != e.ID || term.ValueKey != "PROBATION" {
		t.Fatal("人、雇佣、状态或主职不一致")
	}
	// 预占转实，依据和变更应连到正确版本。
	if seat.State != "USED" || seat.SegmentID == nil || *seat.SegmentID != s.ID || db.HcmPerBasis.Query().CountX(ctx) != 11 || r.RevisionID != s.RevisionID {
		t.Fatal("占用、依据或结果异常")
	}
	if db.HcmPerIdentifier.Query().CountX(ctx) != 3 || db.HcmPerChange.Query().CountX(ctx) < 5 || !bytes.Contains(db.HcmEvent.GetX(ctx, e.LastEventID).Details, []byte("APPLIED")) {
		t.Fatal("工号、变更或审计事件不完整")
	}
}

// onboardTree 从合成开账组织建立对应的已核准时段。
func onboardTree(t *testing.T, a *approvalEnv) time.Time {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	day, start := entryOriginDay(t, a.book.TimeZone)
	var rows []*ent.HcmOrgVersionCreate
	// 每个组织独立审批，整批写入。
	for _, o := range db.OrgUnit.Query().AllX(ctx) {
		r := db.HcmOrgVersion.Create().SetTenantID(1).SetOrgID(int64(o.ID)).SetKind("GROUP").SetName(*o.Name).SetCode(*o.Code).SetStatus("ON").
			SetApprovalID("org-" + *o.Code).SetEvidence("组织版本核准").SetActorID(1).SetValidFrom(day).SetEffectiveAt(start).SetAppliedAt(start)
		if o.ParentID != nil && *o.ParentID != 0 {
			r.SetParentID(int64(*o.ParentID)).SetKind("COMPANY")
		}
		// 平台组织类型以独立核准的门店事实为准。
		if o.ID == 4001 {
			r.SetKind("STORE")
		}
		rows = append(rows, r)
	}
	db.HcmOrgVersion.CreateBulk(rows...).ExecX(ctx)
	return start
}

// entryOriginDay 组织日按业务日存储，核算映射使用当地零时时刻。
func entryOriginDay(t *testing.T, name string) (time.Time, time.Time) {
	t.Helper()
	zone, err := time.LoadLocation(name)
	ensure(t, err)
	return time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2020, 1, 1, 0, 0, 0, 0, zone)
}

// onboardSetup 版本组织启用后使用平台门店号。
func onboardSetup(t *testing.T) *approvalEnv {
	t.Helper()
	return approvalAt(t, func(items []object) []object {
		items[0]["objects"].([]object)[0]["key"] = "4001"
		return approvalItems(items)
	}, "4001")
}
