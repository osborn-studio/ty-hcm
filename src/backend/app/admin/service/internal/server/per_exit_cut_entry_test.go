// 一家公司离职停权后，同一人在另一家的入职填写仍能重新登录接着办。
package server_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"go-wind-admin/app/admin/service/internal/data"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
)

// TestPER58EntryAfterCut 停权只结束旧登录，不能让待填的入职单从“我的入职”消失。
func TestPER58EntryAfterCut(t *testing.T) {
	x := newExitCut52(t)
	x.issue52(t)
	// 离职已批准、尚未到截止时，第二家公司发出入职。
	x.prepareApplicant0037(t, formalApplicant0037{Company: "co2", Existing: x.job.PersonID})
	d := x.register0037(t)
	v, self := x.selfOpen0035(t, d)
	require.Contains(t, entryCases85(t, self), fmt.Sprint(d.CaseID))
	account := int64(x.owner.User)
	before := x.db.Client.HcmAccountEpoch.GetX(x.ctx, account).Version
	x.cutByJob52(t)
	require.Equal(t, before+1, x.db.Client.HcmAccountEpoch.GetX(x.ctx, account).Version)
	// 旧登录必须失效，不能因为保留入口而继续使用。
	self.call(t, entryList85, object{"page": 1, "pageSize": 20}, 401)
	require.Contains(t, entryCases85(t, x.relogin0035(t, v)), fmt.Sprint(d.CaseID))
}

// TestPERExitCutCancelledEntry 另一家公司的入职单已取消，停权后满 30 天仍要能收回入口。
func TestPERExitCutCancelledEntry(t *testing.T) {
	x := newExitCut52(t)
	x.issue52(t)
	x.prepareApplicant0037(t, formalApplicant0037{Company: "co2", Existing: x.job.PersonID})
	d := x.register0037(t)
	r := x.db.Client.HcmRevision.GetX(x.ctx, d.RevisionID)
	q := object{"caseId": fmt.Sprint(r.CaseID), "revisionNo": fmt.Sprint(r.RevisionNo), "expectedVersion": fmt.Sprint(r.Version), "action": "CANCEL", "reason": "合成取消"}
	require.Equal(t, "CANCELLED", approvalConfirm(t, x.reader, q)["state"])
	row := x.db.Client.HcmPerEntryAccess.Query().Where(e.CaseID(d.CaseID)).OnlyX(x.ctx)
	require.Equal(t, "CANCELLED", row.State)
	x.cutByJob52(t)
	// 取消提示随账号升到同一代，期限不变。
	now := x.db.Client.HcmPerEntryAccess.GetX(x.ctx, row.ID)
	require.Equal(t, x.db.Client.HcmAccountEpoch.GetX(x.ctx, row.UserID).Version, now.Epoch)
	require.True(t, row.ExpiresAt.Equal(*now.ExpiresAt))
	n, err := data.RunDueEntryExpiry(x.ctx, x.db.Client, row.ExpiresAt.AddDate(0, 0, 1))
	ensure(t, err)
	require.Equal(t, 1, n)
	require.Equal(t, "INVALID", x.db.Client.HcmPerEntryAccess.GetX(x.ctx, row.ID).State)
}

// entryList85 本人入职单列表，只用登录凭据定位。
const entryList85 = "enterprise-personnel-entry/list"

// entryCases85 返回本人此刻可见的原单编号。
func entryCases85(t *testing.T, f *fixture) []string {
	t.Helper()
	var out []string
	items, _ := f.call(t, entryList85, object{"page": 1, "pageSize": 20}, 200)["items"].([]any)
	for _, row := range items {
		out = append(out, fmt.Sprint(row.(object)["caseId"]))
	}
	return out
}
