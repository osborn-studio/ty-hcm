// 原目录切换运行模式不应解除接管，预约业务按核准生效日核对父链。
package server_test

import (
	"go-wind-admin/pkg/entgo/viewer"
	"strings"
	"testing"
	"time"
)

// TestOrgHistoryLegacy 原始独立模式发现核准源也应拒绝直接改树。
func TestOrgHistoryLegacy(t *testing.T) {
	f := orgHTTP(t)
	x := &orgFixture{fixture: f, source: object{"tenantId": 1, "bookId": "1", "rootId": 1, "evidence": "原目录接管", "reviewer": "reviewer"}, today: "2027-11-01"}
	x.publish(t, x.create("店", "C"))
	f.call(t, "org-units", orgRequest(object{"code": "ROOT", "name": "直接新建", "type": "COMPANY", "status": "ON"}), 409)
}

// TestOrgHistoryScheduledParent 建于明日的门店可作为后天新增部门的上级。
func TestOrgHistoryScheduledParent(t *testing.T) {
	x := orgScenario(t)
	c := x.create("新店", "Z01")
	c["effectiveOn"] = x.tomorrow
	id := x.commitChange(t, c)
	date, err := time.Parse(time.DateOnly, x.tomorrow)
	ensure(t, err)
	child := x.create("服务部", "D01")
	child["parentId"], child["kind"], child["effectiveOn"] = id, "DEPARTMENT", date.AddDate(0, 0, 1).Format(time.DateOnly)
	sub := x.commitChange(t, child)
	v := x.find(t, sub, child["effectiveOn"].(string))
	if v["pathName"] != "合成集团 / 品牌甲 / 新店 / 服务部" {
		t.Fatal("预约上级失联")
	}
	onlyDirectoryRows(t, x.fixture, "org-units", 3)
}

// commitChange 同一核准号必须先在交互接口预览。
func (x *orgFixture) commitChange(t *testing.T, c object) any {
	t.Helper()
	x.publish(t, c)
	req := x.application(t)
	x.call(t, orgPreview, req, 200)
	return x.call(t, orgApply, req, 200)["id"]
}

// TestOrgHistoryEvidence 500 字依据与完整的原因保存在独立档案，受理修订保留可验摘要。
func TestOrgHistoryEvidence(t *testing.T) {
	x := orgScenario(t)
	c := x.create("新店", "Z01")
	c["reason"] = strings.Repeat("验", 500)
	x.commitChange(t, c)
	ctx := viewer.NewSystemViewerContext(t.Context())
	rows := x.db.Client.HcmOrgVersion.Query().AllX(ctx)
	for _, r := range rows {
		if r.ApprovalID == c["approvalId"] && strings.HasPrefix(r.Evidence, "sha256:") && len(r.Evidence) == 71 {
			return
		}
	}
	t.Fatal("缺少摘要")
}
