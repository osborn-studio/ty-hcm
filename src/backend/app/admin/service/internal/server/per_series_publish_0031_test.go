// 发单只允许使用双人正式核准的工号序列，一次核准只登记一条公司水位。
package server_test

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpercounter"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
)

// TestPER0031PublishedStaff 双人发布和重复回查共用同一个公司计数器，换版不重新开号。
func TestPER0031PublishedStaff(t *testing.T) {
	a := ruleOffice11(t)
	guardDocket14(t, a.fixture)
	spec := object{"seriesKey": "staff-no-co1", "prefix": "ST", "width": 5, "start": 1, "maxEvidence": "initial"}
	q := a.publication11(t, "NUMBER", "STAFF", spec)
	q.Draft.Key, q.Draft.From = "staff-no-co1", "2023-01-01"
	first := a.publish11(t, q, 0)
	before := a.staffPolicy0031(t, first)
	// 只换核准原件，不跳号、不换代、不挪用另一家公司水位。
	next := a.publication11(t, "NUMBER", "STAFF", spec)
	next.Draft.Key, next.Draft.From, next.Draft.Revision = q.Draft.Key, "2024-01-01", 2
	after := a.staffPolicy0031(t, a.publish11(t, next, first))
	if after.PolicyID != first || before.ID != after.ID || before.CounterID != after.CounterID || before.Generation != after.Generation || before.CheckRevisionID == after.CheckRevisionID {
		t.Fatal("续版改变号段或复用了旧核准凭据")
	}
}

// staffPolicy0031 关联的真实核准人、计数器和核号修订必须来自本次公司核准版。
func (a *approvalEnv) staffPolicy0031(t *testing.T, id int64) *ent.HcmPerSeries {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	count := db.HcmPerCounter.Query().Where(hcmpercounter.SeriesKey("staff-no-co1")).OnlyX(ctx)
	s, err := db.HcmPerSeries.Query().Only(ctx)
	ensure(t, err)
	if count.NextValue != 1 || count.PolicyID != id || count.ID != s.CounterID || s.VerifiedMax != 0 || s.CompanyKey != "co1" || s.Prefix != "ST" || s.State != "NORMAL" {
		t.Fatal("公司核准后水位和正式计数器不符")
	}
	// 签名来自本次政策的独立核准人，凭据不能指向其他公司的批准件。
	p := db.HcmPerPolicy.GetX(ctx, id)
	proof := db.HcmPerEvidence.Query().Where(hcmperevidence.RevisionID(s.CheckRevisionID), hcmperevidence.EventKey("STAFF_CHECK")).OnlyX(ctx)
	if proof.Edition != p.RevisionNo || proof.BindingID != *p.CheckerBindingID || proof.BookID != a.book.ID || proof.TenantID != p.TenantID {
		t.Fatal("核号批准人或范围不符")
	}
	return s
}
