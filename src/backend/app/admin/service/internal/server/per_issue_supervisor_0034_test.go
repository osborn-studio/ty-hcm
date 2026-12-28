// 岗位带出两位有效上级时的正式发单：不选定不得猜测，明确选定后按所选上级发单。
package server_test

import (
	"crypto/rand"
	"encoding/base64"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	hcmcommand "go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	hcmperperson "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/perfile"
)

// secondManagerRow34 与首位上级同店同岗位的第二位在职人员，证件、原工号和银行卡均不同。
var secondManagerRow34 = []string{"合成上级二", "13800000002", "其他", "000009", "0009", "co1", "4001", "4001", "post1", "全职", "pay2", "6800.00", "合成银行", "000000000002", "2020-01-02", "正式", "", "是", "是", ""}

// secondManagerFile34 复用已签认的启用名单模板，只追加第二位在职人员一行。
func secondManagerFile34(t *testing.T) string {
	t.Helper()
	raw, err := perfile.OpeningLayout.Template(nil)
	require.NoError(t, err)
	sheet, err := perfile.ReadWorkbook(raw)
	require.NoError(t, err)
	sheet[0].Rows = append(sheet[0].Rows, secondManagerRow34)
	raw, err = perfile.Workbook(sheet)
	require.NoError(t, err)
	return base64.StdEncoding.EncodeToString(raw)
}

// openSecondManager34 沿用首次启用已发的授权，经正式启用入口由独立核对人放行第二位在职人员并返回其人员键。
func openSecondManager34(t *testing.T, x *formal0037) string {
	t.Helper()
	prior := x.store.Uses
	o := &originals21{approvalEnv: x.approvalEnv, store: x.store}
	x.store.Uses = data.UseGuard{Clock: o, Scopes: o.scopes}
	q := object{"objectId": "a", "templateKey": "rule-HISTORY", "requestId": rand.Text(), "content": secondManagerFile34(t)}
	q["snapshot"] = x.reader.call(t, openingPath60+"preview", q, 200)["snapshot"]
	sent := x.reader.call(t, openingPath60+"submit", q, 200)
	// 同一自然人回避已由首次启用核过，这里只核独立核对放行和重放不重复建档。
	check := object{"objectId": "a", "requestId": rand.Text(), "groupId": sent["groupId"], "decision": "PASS", "snapshot": sent["snapshot"]}
	require.Equal(t, "APPLIED", x.checker.call(t, openingPath60+"review", check, 200)["state"])
	require.Equal(t, "APPLIED", x.checker.call(t, openingPath60+"review", check, 200)["state"])
	x.store.Uses = prior
	return x.db.Client.HcmPerPerson.Query().Where(hcmperperson.DisplayName("合成上级二")).OnlyX(x.ctx).PersonKey
}

// countIssue34 统计原单和发单命令数量，用于核对拒绝路径没有写入。
func countIssue34(x *formal0037) [2]int {
	return [2]int{x.db.Client.HcmPerDocket.Query().CountX(x.ctx), x.db.Client.HcmCommand.Query().Where(hcmcommand.ActionCode("PER_ENTRY_ISSUE")).CountX(x.ctx)}
}

// TestPER0034TwoSupervisorsIssueHTTP 岗位有两位在职上级时，不选定上级的发单被拒且不留单据，选定其一后发单成功。
func TestPER0034TwoSupervisorsIssueHTTP(t *testing.T) {
	x := startFormal0037(t)
	x.manager0037(t)
	second := openSecondManager34(t, x)
	// 岗位的上级指向两位在职者所在的稳定岗位，发单时须在两人中选定。
	x.db.Client.HcmPerPostVersion.Update().SetReportsTo("post1").ExecX(x.ctx)
	key := x.seedIssueRegistration0037(t)
	counts := countIssue34(x)
	// 两位候选时不猜测，缺上级的发单整笔拒绝且不落单据或命令。
	q := x.issueRequest0037(key)
	delete(q["terms"].(object), "supervisor")
	require.Equal(t, "PER_CONFLICT", x.reader.call(t, issuePath, q, 409)["reason"])
	require.Equal(t, counts, countIssue34(x))
	// 明确选定第二位上级即可发单。
	q = x.issueRequest0037(key)
	q["terms"].(object)["supervisor"] = second
	require.Equal(t, "FILL", x.reader.call(t, issuePath, q, 200)["state"])
	require.Equal(t, counts[0]+1, x.db.Client.HcmPerDocket.Query().CountX(x.ctx))
}
