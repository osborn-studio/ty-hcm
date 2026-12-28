// 通过同一配置命令交叉验证各类配置的授权、核准收口及业务发布，不注入许可函数。
package server_test

import (
	"encoding/json"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmorgversion"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpercapacity"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpercounter"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperpostversion"
	"go-wind-admin/app/admin/service/internal/data/ent/position"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/pkg/entgo/viewer"
)

// publication11 使用同一账套与员工资格口径构造不同核准原件。
func (a *approvalEnv) publication11(t *testing.T, kind, subtype string, spec object) directory.PolicyCommand {
	t.Helper()
	s := configDraft11(t, a)
	spec["schemaVersion"], spec["subtype"], spec["companyKey"] = 1, subtype, "co1"
	spec["bookScope"], spec["orgScope"] = []int64{a.book.ID}, []int64{4001}
	spec["zone"], spec["business"], spec["basis"] = a.book.TimeZone, "PER", "source"
	raw, err := json.Marshal(spec)
	ensure(t, err)
	s.Draft.Kind, s.Draft.Key, s.Draft.Spec = kind, "rule-"+subtype, raw
	return s
}

// publish11 只有真实准备人能准备，只有独立核准人能签发原号。
func (a *approvalEnv) publish11(t *testing.T, q directory.PolicyCommand, prior int64) int64 {
	t.Helper()
	maker, checker := configActor11(t, a.reader), configActor11(t, a.checker)
	configDenied11(t, checker, q)
	id := configTwice11(t, maker, q)
	decision := policyDecision11(t, a, id, prior)
	configDenied11(t, maker, decision)
	if configTwice11(t, checker, decision) != id {
		t.Fatal("错用核准件")
	}
	v := a.db.Client.HcmPerPolicy.GetX(viewer.NewSystemViewerContext(t.Context()), id)
	if v.State != "CONFIRMED" || v.MakerBindingID == nil || v.CheckerBindingID == nil || *v.MakerBindingID == *v.CheckerBindingID {
		t.Fatal("配置核准没有保留两份独立绑定")
	}
	return id
}

// TestPER0011RealNumber 真实准备和核准后续版，计数器只改挂一次，原号水位及摘要保留。
func TestPER0011RealNumber(t *testing.T) {
	a := ruleOffice11(t)
	guardDocket14(t, a.fixture)
	spec := object{"seriesKey": "person-no-1", "prefix": "P", "width": 6, "start": 37, "maxEvidence": "max-a"}
	q := a.publication11(t, "NUMBER", "PERSON", spec)
	q.Draft.Key = "person-no-1"
	first := a.publish11(t, q, 0)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	original := db.HcmPerPolicy.GetX(ctx, first)
	spec["width"], spec["start"] = 5, 0
	next := a.publication11(t, "NUMBER", "PERSON", spec)
	next.Draft.Key, next.Draft.Revision, next.Draft.From = q.Draft.Key, 2, "2028-02-01"
	id := a.publish11(t, next, first)
	// 主库内原数值不回退，旧版只收短一次。
	old := db.HcmPerPolicy.GetX(ctx, first)
	counter := db.HcmPerCounter.Query().Where(hcmpercounter.SeriesKey(q.Draft.Key)).OnlyX(ctx)
	if counter.PolicyID != id || counter.NextValue != 37 || old.Digest != original.Digest || old.ClosedBy == nil || *old.ClosedBy != id {
		t.Fatal("换版改变序列水位或旧摘要")
	}
}

// TestPER0011RealCapacity 核准真实岗位，再按原名册发布编制，核准前后均不能越权。
func TestPER0011RealCapacity(t *testing.T) {
	a := ruleOffice11(t)
	guardDocket14(t, a.fixture)
	row := a.postForCapacity11(t)
	// 编制引用实际发布的岗位版本，不能用输入里的岗位号代替。
	capacity := object{"positionKey": "post1", "postId": row.ID, "quotaKey": "quota1", "rosterRevision": 1, "limit": 3}
	linked := a.publish11(t, a.publication11(t, "APPROVAL", "CAPACITY", capacity), 0)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	count := db.HcmPerCapacity.Query().Where(hcmpercapacity.PolicyID(linked)).OnlyX(ctx)
	if count.LimitCount != 3 || count.OrgID != 4001 || count.QuotaKey != row.QuotaKey {
		t.Fatal("编制与原名册不匹配")
	}
}

// postForCapacity11 共用同一份经过独立核准的真实名册。
func (a *approvalEnv) postForCapacity11(t *testing.T) *ent.HcmPerPostVersion {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	org := db.HcmOrgVersion.Query().Where(hcmorgversion.OrgID(4001)).OnlyIDX(ctx)
	pos := db.Position.Query().Where(position.Code("post1")).OnlyIDX(ctx)
	post := object{"orgVersionId": org, "positionKey": "post1", "employerKey": "co1", "departmentId": 4001,
		"quotaKey": "quota1", "positionId": pos, "locationKey": "S1", "rosterRevision": 1}
	id := a.publish11(t, a.publication11(t, "APPROVAL", "POST", post), 0)
	return db.HcmPerPostVersion.Query().Where(hcmperpostversion.PolicyID(id)).OnlyX(ctx)
}

// TestPER0011RealFormats 独立准备与核准同时覆盖核算、启用与证件核对配置。
func TestPER0011RealFormats(t *testing.T) {
	a := ruleOffice11(t)
	guardDocket14(t, a.fixture)
	pay := object{"group": "G1", "payor": "C1", "unit": "CNY", "currency": "CNY", "responsibilityVersion": 7}
	enable := object{"employerKey": "co1", "enabledFrom": "2028-01-01"}
	card := object{"type": "ID", "normalization": "V1", "markerVersion": 5}
	a.publish11(t, a.publication11(t, "APPROVAL", "PAYROLL", pay), 0)
	a.publish11(t, a.publication11(t, "APPROVAL", "ENABLE", enable), 0)
	a.publish11(t, a.publication11(t, "MATCH", "CARD", card), 0)
}
