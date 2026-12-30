// 事项 56 对照、动作与权限投影回归。
package directory

import (
	"github.com/stretchr/testify/require"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"testing"
	"time"
)

// TestPER56CardScope 换卡入口只使用正式办理所需的授权。
func TestPER56CardScope(t *testing.T) {
	require.Equal(t, map[string]string{"bank.name": "read", "bank.number": "read", "bank.photo": "original"}, editPageFields("requestCard"))
}

// TestPER56Replacement 未送审状态不冻结原安排。
func TestPER56Replacement(t *testing.T) {
	d := &ent.HcmPerDocket{Stage: "SUBMIT", Kind: "EXIT_REPLACE"}
	a := &approvalTicket{ticket: &ticket{record: &ent.HcmCase{}}, owners: &caseOwners{docket: d}}
	a.Value.State = "DRAFT"
	require.False(t, a.exitRelated().Active)
	// 在审替代仍然阻止其他安排。
	d.Stage = "PENDING"
	require.True(t, a.exitRelated().Active)
}

// TestPER56Comparison 限于终审和获权字段，不与普通申请原因混用。
func TestPER56Comparison(t *testing.T) {
	c := comparison{detail: &api.PersonnelComparison{}, base: per.InitialFieldMatrix()}
	c.showExemption("合成劳务按次结算")
	require.Equal(t, "合成劳务按次结算", c.detail.After["exemptReason"])
	// 移除查看意见资格不能读取自由文本。
	c.base["approvalView"]["opinion"] = "none"
	c.detail = &api.PersonnelComparison{}
	c.showExemption("不应出现")
	require.Empty(t, c.detail.After)
}

// TestPER56Profile 缺号补录限于确实无前值的证件。
func TestPER56Profile(t *testing.T) {
	p := &profilePayload{Field: "ID"}
	require.NoError(t, p.checkPrevious(nil, &ent.NotFoundError{}))
	require.Error(t, p.checkPrevious(&ent.HcmPerProfile{ID: 1, Version: 1}, nil))
	p.Field = "NAME"
	require.Error(t, p.checkPrevious(nil, &ent.NotFoundError{}))
}

// TestPER56Supervisor 多候选未选时待核单要指出缺项，不用笼统版本冲突代替。
func TestPER56Supervisor(t *testing.T) {
	out := &api.EntryVerificationView{}
	checkSupervisor(out, per.IssueTerms{Eligible: []string{"a", "b"}})
	require.Equal(t, []string{"SUPERVISOR"}, out.Blockers)
	out.Blockers = nil
	checkSupervisor(out, per.IssueTerms{Arrangement: per.EntryArrangement{Supervisor: "a"}})
	require.Empty(t, out.Blockers)
}

// TestPER56ProxyEvents 代录开始签署和改后签署均为交件，暂存不得刷新时间。
func TestPER56ProxyEvents(t *testing.T) {
	var page EntryPage
	for i, key := range []string{"SAVE", "START", "SAVE", "EDIT", "SAVE"} {
		row := &ent.HcmEvent{EventCode: "WF_PER_PROXY_" + key, CreatedAt: time.Unix(int64(i+1), 0).UTC()}
		page.addRecords([]*ent.HcmEvent{row}, nil, false)
		latest := submittedTime(page.Records)
		if i == 0 {
			require.Nil(t, latest)
			continue
		}
		require.NotNil(t, latest)
		require.Equal(t, time.Unix(int64(((i+1)/2)*2), 0).UTC().Format(time.RFC3339), *latest)
	}
}
