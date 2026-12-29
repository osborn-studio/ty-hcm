// 核对人失权后只允许独立处置，普通核对接口继续拒绝无权人员。
package server_test

import (
	"fmt"
	"github.com/stretchr/testify/require"
	rv "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	owner "go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffowner"
	"testing"
)

// blockedReview5 先通过工作台找到唯一受阻组，核对人和经办人不能看到处置列表。
func blockedReview5(t *testing.T, agent, owner *fixture, kind string) object {
	t.Helper()
	query := object{"tab": "blocked", "page": 1, "pageSize": 20}
	rows := agent.call(t, approvalPath+"desk", query, 200)
	require.Equal(t, "1", rows["total"])
	row := rows["items"].([]any)[0].(object)
	require.Equal(t, kind, row["kind"])
	require.Equal(t, []any{"REVIEW_CANDIDATES"}, row["actions"])
	require.Empty(t, owner.call(t, approvalPath+"desk", query, 200)["items"])
	// 将当前核对任务版本传给只读名单，其他用户同号无权。
	q := object{"caseId": row["caseId"], "revisionNo": fmt.Sprint(row["revision"]), "expectedVersion": row["version"], "generation": row["generation"], "action": kind}
	owner.call(t, candidatePath4, q, 403)
	page := agent.call(t, candidatePath4, q, 200)
	require.Equal(t, "0", page["total"])
	require.Equal(t, []any{"RETURN_" + kind}, page["actions"])
	return q
}

// TestPERPage0005ReviewName 原池仍有人不得重派，撤权后按最新全集重新选人。
func TestPERPage0005ReviewName(t *testing.T) {
	x, _ := startNameEnv28(t, nameCatalog28)
	v := pendingNames28(t, x)
	agent := reviewAgent28(t, x, "m5", "recover", "exception_return")
	require.Empty(t, agent.call(t, approvalPath+"desk", object{"tab": "blocked"}, 200)["items"])
	revokeCheckName28(t, x)
	q := blockedReview5(t, agent, v.reader, "NAME")
	other := reviewAgent28(t, x, "m4", "checkName")
	page := agent.call(t, candidatePath4, q, 200)
	require.Equal(t, "1", page["total"])
	require.Equal(t, []any{"REASSIGN_NAME"}, page["actions"])
	require.NotEmpty(t, page["items"].([]any)[0].(object)["name"])
	// 资格恢复后不能再使用无人退回。
	q["action"], q["reason"] = "RETURN_NAME", "旧页无人"
	agent.call(t, approvalPath+"preview", q, 409)
	// 当前来源自动派发，不允许指定核对人。
	q["action"], q["reason"] = "REASSIGN_NAME", "原核对人已失权"
	approvalConfirm(t, agent, q)
	require.Len(t, nameTaskPage28(t, other.call(t, "enterprise-personnel/names/tasks", object{}, 200)).Items, 1)
}

// TestPERPage0005ReviewStaff 原册无人可核时退回，不能认领旧号。
func TestPERPage0005ReviewStaff(t *testing.T) {
	z := startFormal0037(t).beginOldStaff0030(t)
	z.attach0030(t)
	before := z.db.Client.HcmPerStaffOwner.Query().IDsX(z.ctx)
	agent := reviewAgent28(t, z.formal0037, "m5", "recover", "exception_return")
	revoke := directRequest(t, z.fixture, z.account, "REVOKE")
	revoke["recordId"], revoke["recordVersion"] = z.verifyGrant["id"], z.verifyGrant["version"]
	directCommit(t, z.fixture, revoke)
	q := blockedReview5(t, agent, z.reader, "OLD_STAFF")
	q["action"], q["reason"] = "RETURN_OLD_STAFF", "暂无能查看原册的核对人"
	out := approvalConfirm(t, agent, q)
	require.Equal(t, "RETURNED", out["state"])
	checkReviewResult5(t, agent, z.reader, q)
	require.ElementsMatch(t, before, z.db.Client.HcmPerStaffOwner.Query().IDsX(z.ctx))
	require.False(t, z.db.Client.HcmPerStaffOwner.Query().Where(owner.CompanyKey("co1"), owner.StaffNo("0009")).ExistX(z.ctx))
}

// checkReviewResult5 原号仅限本人回查，重发不再次修改核对行。
func checkReviewResult5(t *testing.T, agent, owner *fixture, q object) {
	t.Helper()
	in := object{"caseId": q["caseId"], "action": q["action"], "requestId": q["requestId"], "resultOnly": true}
	require.Equal(t, q["action"], agent.call(t, approvalPath+"preview", in, 200)["resultAction"])
	owner.call(t, approvalPath+"preview", in, 403)
	require.Equal(t, "RETURNED", agent.call(t, approvalPath+"change", q, 200)["state"])
}

// TestPERPage0005ReviewCard 新核对人须有原件资格，名单不得显示原卡资料。
func TestPERPage0005ReviewCard(t *testing.T) {
	c, item, _ := pendingAccess27(t)
	x := c.x
	x.viewCard27(t, item, c.read)
	agent := reviewAgent28(t, x, "m5", "recover", "exception_return")
	require.Empty(t, agent.call(t, approvalPath+"desk", object{"tab": "blocked"}, 200)["items"])
	revokeCardGrant27(t, x, "checker", cardGrants27{checker: c.checkGrant})
	q := blockedReview5(t, agent, x.reader, "CARD")
	// 新人不能直接使用前任的核看回执。
	other := reviewAgent28(t, x, "m4", "card_check")
	page := agent.call(t, candidatePath4, q, 200)
	require.Equal(t, "1", page["total"])
	require.NotContains(t, page["items"].([]any)[0].(object), "number")
	q["action"], q["reason"] = "REASSIGN_CARD", "原核对人已失权"
	approvalConfirm(t, agent, q)
	require.Len(t, other.call(t, cardPath27+"reviews", c.read, 200)["items"], 1)
	c.adoptReassigned27(t, other, item)
}

// TestPERPage0005ReviewOpening 无人时只能退回本次名单人组，不能创建工作。
func TestPERPage0005ReviewOpening(t *testing.T) {
	x := startFormal0037(t)
	openingGrant60(t, x)
	in := openingRequest60("rule-HISTORY", pairOpening60(t, x))
	in["snapshot"] = x.reader.call(t, openingPath60+"preview", in, 200)["snapshot"]
	x.reader.call(t, openingPath60+"submit", in, 200)
	agent := reviewAgent28(t, x, "m5", "recover", "exception_return")
	// 撤回核对授权后只允许独立处置。
	g := (&crossBook60{x: x}).grantIn(t, x.book.ID, x.checkerHR.User.UserID, "enroll_check")
	revoke := directRequest(t, x.fixture, g.UserID, "REVOKE")
	revoke["recordId"], revoke["recordVersion"] = g.ID, g.Version
	directCommit(t, x.fixture, revoke)
	q := blockedReview5(t, agent, x.reader, "OPENING")
	q["action"], q["reason"] = "RETURN_OPENING", "暂无核对人，整组退回"
	out := approvalConfirm(t, agent, q)
	require.Equal(t, "RETURNED", out["state"])
	require.Zero(t, x.db.Client.HcmPerEmployment.Query().CountX(x.ctx))
	row := x.db.Client.HcmPerReview.Query().Where(rv.Kind("REVIEW"), rv.State("RETURNED")).OnlyX(x.ctx)
	require.Nil(t, row.Verdict)
	require.Nil(t, row.CheckActorKey)
}

// TestPERPage0005ReviewNameReturn 无人退回不代签，补权后仍由经办按原单请人核对。
func TestPERPage0005ReviewNameReturn(t *testing.T) {
	x, _ := startNameEnv28(t, nameCatalog28)
	v := pendingNames28(t, x)
	old := pendingNameReview28(t, x, v.d)
	agent := reviewAgent28(t, x, "m5", "recover", "exception_return")
	revokeCheckName28(t, x)
	q := blockedReview5(t, agent, v.reader, "NAME")
	q["action"], q["reason"] = "RETURN_NAME", "核对人不足"
	require.Equal(t, "RETURNED", approvalConfirm(t, agent, q)["state"])
	row := x.db.Client.HcmPerReview.GetX(x.ctx, old.ID)
	require.Nil(t, row.CheckActorKey)
	require.Nil(t, row.Verdict)
	// 不伪造核对结果，须待新核对人接单。
	other := reviewAgent28(t, x, "m4", "checkName")
	approvalConfirm(t, v.reader, approvalAction(v.draft, "REDISPATCH"))
	require.Len(t, nameTaskPage28(t, other.call(t, "enterprise-personnel/names/tasks", object{}, 200)).Items, 1)
}

// TestPERPage0005ReviewCardReturn 独立退回关闭失效任务，不写核对结论和卡号。
func TestPERPage0005ReviewCardReturn(t *testing.T) {
	c, item := blockedCard27(t)
	x := c.x
	agent := reviewAgent28(t, x, "m5", "recover", "exception_return")
	q := blockedReview5(t, agent, x.reader, "CARD")
	q["action"], q["reason"] = "RETURN_CARD", "暂时无人核卡"
	require.Equal(t, "RETURNED", approvalConfirm(t, agent, q)["state"])
	row := x.db.Client.HcmPerReview.GetX(x.ctx, cardID27(t, item["reviewId"]))
	require.Nil(t, row.CheckActorKey)
	require.Nil(t, row.Verdict)
	require.Equal(t, c.old.ID, x.cardCurrent27(t, c.person).ID)
}

// TestPERPage0005ReviewRedispatch 处置人可按原入口请人核对，但不得打断在办任务。
func TestPERPage0005ReviewRedispatch(t *testing.T) {
	x, _ := startNameEnv28(t, nameCatalog28)
	v := pendingNames28(t, x)
	agent := reviewAgent28(t, x, "m5", "recover")
	q := approvalAction(v.draft, "REDISPATCH")
	agent.call(t, approvalPath+"preview", q, 403)
	revokeCheckName28(t, x)
	other := reviewAgent28(t, x, "m4", "checkName")
	approvalConfirm(t, agent, q)
	require.Len(t, nameTaskPage28(t, other.call(t, "enterprise-personnel/names/tasks", object{}, 200)).Items, 1)
}
