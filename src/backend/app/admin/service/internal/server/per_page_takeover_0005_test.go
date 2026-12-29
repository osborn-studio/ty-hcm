// 接手名单复用原单授权和实际办理资格。
package server_test

import (
	"fmt"
	"github.com/stretchr/testify/require"
	"testing"
)

// TestPERPage0005Takeover 撤权后仅处置人能看到有资格的另一位经办。
func TestPERPage0005Takeover(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: handoverCatalog16})
	next := x.approvalAgent(t, "entry", "verify")
	perDirect(t, x.fixture, x.account, "takeover")
	reasonVault0016(t, x.checker)
	d := x.register0037(t)
	r := x.db.Client.HcmRevision.GetX(x.ctx, d.RevisionID)
	q := object{"action": "TAKEOVER", "caseId": fmt.Sprint(d.CaseID), "revisionNo": fmt.Sprint(r.RevisionNo), "expectedVersion": fmt.Sprint(r.Version)}
	const path = approvalPath + "candidates"
	require.NotContains(t, x.reader.call(t, path, q, 403), "items")
	// 在原经办仍能办理时不得随意换人。
	require.Empty(t, x.checker.call(t, path, q, 200)["items"])
	a := &takeoverSample{x.approvalEnv, x.checker, d, r, q}
	a.revokeEntry0016(t)
	checkOfficer0005(t, x)
	out := x.checker.call(t, path, q, 200)
	require.Equal(t, "1", out["total"])
	row := out["items"].([]any)[0].(object)
	require.EqualValues(t, configActor11(t, next).User.MembershipID, row["memberId"])
	require.Equal(t, "一店", row["storeName"])
	require.NotEmpty(t, row["name"])
}

// checkOfficer0005 处置人按单接手，不得到薪资和员工资料。
func checkOfficer0005(t *testing.T, x *formal0037) {
	out := x.checker.call(t, pageEntries1, object{}, 200)
	require.Equal(t, "1", out["total"])
	item := out["items"].([]any)[0].(object)
	require.Contains(t, item["actions"], "TAKE_OVER")
	require.NotContains(t, item, "employeeName")
}
