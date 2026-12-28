//go:build per_batch78

// 第 7、8 批合并后启用，跟进事项完全由正式离职确认产生。
package server_test

import (
	"crypto/rand"
	"encoding/json"

	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperfollowup"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperhandoff"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0051FollowupFormalExit 正式发起、送审、终审、停权回执与确认后只处理人工项。
func TestPER0051FollowupFormalExit(t *testing.T) {
	c := followupIssue51(t)
	q := c.issueInput50(t)
	q["handovers"] = []object{{"title": "交还钥匙", "owner": "m2", "completed": false, "note": "验收后归档"}}
	draft := c.reader.call(t, issuePath50, q, 200)
	sent := approvalConfirm(t, c.reader, approvalAction(draft, "SUBMIT"))
	ready := approvalConfirm(t, c.checker, approvalAction(sent, "APPROVE"))
	c.actualCut51(t)
	approvalConfirm(t, c.officer, entryAction(ready, "CONFIRM_EXIT"))
	// 负责人无整单权限时也可查看，七个系统项不得混入。
	query := object{"caseId": draft["caseId"]}
	require.Len(t, postFollowup38(t, c.checker, followupCall38{"detail", query}, 200)["items"], 1)
	item := exitFollowup51(t, c.checker, query, "1")
	require.Equal(t, "PENDING", item["status"])
	require.Equal(t, "MANUAL", item["routing"])
	perDirect(t, c.fixture, c.account, "handle")
	db, ctx := c.db.Client, viewer.NewSystemViewerContext(t.Context())
	original := db.HcmPerHandoff.Query().Where(hcmperhandoff.Kind("CUSTOM")).OnlyX(ctx)
	checkExitCorrection51(t, c.checker, query, item)
	require.Equal(t, handoffSnapshot51(t, original), handoffSnapshot51(t, db.HcmPerHandoff.GetX(ctx, original.ID)))
	require.Equal(t, 7, db.HcmPerFollowup.Query().Where(hcmperfollowup.Status("VERIFY")).CountX(ctx))
}

// followupIssue51 沿用正式发起夹具，额外配置交接经办，不预置离职单、交接或跟进。
func followupIssue51(t *testing.T) *closing0017 {
	t.Helper()
	a := setupTermCatalog(t, func(items []object) []object { return followupHandleExtend(exitClosingItems(items)) })
	originalUse0033(t, a)
	officer := a.approvalAgent(t, "confirm_exit", "exit")
	perDirect(t, a.fixture, a.userID, "exit")
	perDirect(t, a.fixture, a.account, "exit_approve")
	a.call(t, exitPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	installPool0015(t, a.fixture)
	issueVault50(t, a.reader, officer, a.checker)
	return &closing0017{termEnv: a, officer: officer}
}

// exitFollowup51 仅经页面回读定位同一事项的指定版次。
func exitFollowup51(t *testing.T, reader *fixture, query object, edition string) object {
	t.Helper()
	detail := postFollowup38(t, reader, followupCall38{"detail", query}, 200)

	for _, raw := range detail["items"].([]any) {
		item := raw.(object)
		if item["kind"] == "CUSTOM" && item["edition"] == edition {
			return item
		}
	}
	t.Fatal("未找到离职人工事项", edition)
	return nil
}

// checkExitCorrection51 经正式入口办结并追加更正，原版依据不被覆盖。
func checkExitCorrection51(t *testing.T, reader *fixture, query, item object) {
	t.Helper()
	body := object{"caseId": query["caseId"], "followupId": item["id"], "expectedEdition": item["edition"], "expectedVersion": item["version"], "proofRef": "verified-exit", "requestId": rand.Text()}
	closed := postFollowup38(t, reader, followupCall38{"close", body}, 200)
	require.Equal(t, "CLOSED", closed["status"])
	// 更正以已办回执的新并发版本为准。
	body["expectedVersion"], body["correctionKey"] = closed["version"], "exit-amend"
	body["requestId"], body["proofRef"] = rand.Text(), "amended-exit"
	corrected := postFollowup38(t, reader, followupCall38{"correct", body}, 200)
	require.Equal(t, item["id"], corrected["priorId"])
	first := exitFollowup51(t, reader, query, "1")
	require.Equal(t, true, first["superseded"])
	require.Equal(t, "verified-exit", first["proofRef"])
	second := exitFollowup51(t, reader, query, "2")
	require.Equal(t, corrected["followupId"], second["id"])
	require.Equal(t, "CLOSED", second["status"])
	require.Equal(t, "amended-exit", second["proofRef"])
}

// handoffSnapshot51 对比完整持久化字段，排除 Ent 驱动与日志函数。
func handoffSnapshot51(t *testing.T, row any) string {
	t.Helper()
	raw, err := json.Marshal(row)
	require.NoError(t, err)
	return string(raw)
}
