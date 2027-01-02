// 网页六个接口：3.6 节每种失败原因、重复提交、入职专用账号和管理员。
package server_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/agenttoken"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestAgentWebCode 没登录的不能看也不能允许。短码不存在、已处理说法相同。
func TestAgentWebCode(t *testing.T) {
	f := withAgent(t, templateFixture(t))
	device, code := f.begin(t)
	in := f.allowance(f.token, code, "profile:self")
	for path, body := range map[string]object{agentViewPath: {"userCode": code}, agentDecidePath: in, agentListPath: {}, agentRevokePath: {"id": "1", "requestKey": "k"}} {
		require.Equal(t, 401, f.web("", path, body).code, path)
	}
	require.Equal(t, "pending_login", f.poll(device).body["status"])
	unknown := f.web(f.token, agentViewPath, object{"userCode": "BBBB-BBBB"})
	denied(t, unknown, 404, "AGENT_CODE_INVALID")
	require.Equal(t, 200, f.web(f.token, agentDecidePath, in).code)
	// 已处理的短码，看和决定两步都一样，换个编号也不行。
	in["requestKey"] = "again"
	for _, got := range []agentReply{f.web(f.token, agentViewPath, object{"userCode": code}), f.web(f.token, agentDecidePath, in)} {
		require.Equal(t, []any{404, unknown.raw}, []any{got.code, got.raw})
	}
}

// TestAgentWebGuess 十分钟内输错五次停十分钟，带等待时间。别人照常。
func TestAgentWebGuess(t *testing.T) {
	f := withAgent(t, templateFixture(t))
	other := f.clerk(t, "clerk_a", "directory:org:read")
	_, code := f.begin(t)
	for n := range 5 {
		in := object{"userCode": fmt.Sprintf("BBBB-BBB%c", "BCDFG"[n]), "decision": "DENY", "requestKey": fmt.Sprint(n)}
		denied(t, f.web(f.token, []string{agentViewPath, agentDecidePath}[n%2], in), 404, "AGENT_CODE_INVALID")
	}
	// 这时短码对了也不行，别人照常。
	got := f.web(f.token, agentViewPath, object{"userCode": code})
	denied(t, got, 429, "AGENT_CODE_LIMITED")
	require.Regexp(t, `^(600|59\d)$`, got.header.Get("Retry-After"))
	denied(t, f.web(f.token, agentDecidePath, object{"userCode": code, "decision": "DENY", "requestKey": "k"}), 429, "AGENT_CODE_LIMITED")
	require.Equal(t, 200, f.web(other.token, agentViewPath, object{"userCode": code}).code)
	f.pass(10 * time.Minute)
	_, fresh := f.begin(t)
	require.Equal(t, 200, f.web(f.token, agentViewPath, object{"userCode": fresh}).code)
}

// TestAgentWebReplay 同一个人用同一个编号重复提交，返回第一次的结果。内容不同则拒绝，短码失效后不再保留。
func TestAgentWebReplay(t *testing.T) {
	f := withAgent(t, templateFixture(t))
	device, code := f.begin(t)
	in := f.allowance(f.token, code, "todo:self", "profile:self")
	first := f.web(f.token, agentDecidePath, in)
	for range 6 {
		require.Equal(t, first.raw, f.web(f.token, agentDecidePath, in).raw)
	}
	// 范围的次序不同不算换内容，取回以后重复提交也一样。
	in["scopes"] = []string{"profile:self", "todo:self"}
	require.Equal(t, 200, f.poll(device).code)
	require.Equal(t, first.raw, f.web(f.token, agentDecidePath, in).raw)
	checkAgentConflict(t, f, in)
	require.Len(t, f.rows(t), 1)
	// 短码失效以后不再认。
	f.pass(10 * time.Minute)
	denied(t, f.web(f.token, agentDecidePath, in), 404, "AGENT_CODE_INVALID")
}

// checkAgentConflict 同一个编号每次只换一处内容，都要拒绝。
func checkAgentConflict(t *testing.T, f *agentBook, in object) {
	t.Helper()
	for key, value := range map[string]any{"days": 31, "scopes": []string{"profile:self"}, "decision": "DENY", "userCode": "BBBB-BBBB"} {
		other := object{}
		for k, v := range in {
			other[k] = v
		}
		other[key] = value
		denied(t, f.web(f.token, agentDecidePath, other), 409, "AGENT_REQUEST_CONFLICT")
	}
}

// TestAgentWebInvalid 不合规的内容拒绝，不计入输错次数，短码仍可使用。
func TestAgentWebInvalid(t *testing.T) {
	f := withAgent(t, templateFixture(t))
	_, code := f.begin(t)
	for key, values := range map[string][]any{"decision": {"", "allow", "YES"}, "days": {0, 91}, "requestKey": {"", "有空格", strings.Repeat("k", 129)},
		"scopes": {[]string{}, []string{"personnel:read"}, []string{"todo:self", "todo:self"}, []string{"PROFILE:SELF"}}, "bookId": {"", "0", "-1", "abc", "1.5"}} {
		for _, value := range values {
			in := f.allowance(f.token, code, "todo:self")
			in[key] = value
			denied(t, f.web(f.token, agentDecidePath, in), 400, "AGENT_INVALID")
		}
	}
	// 前面都没有用掉短码。
	require.Equal(t, 200, f.web(f.token, agentDecidePath, f.allowance(f.token, code, "todo:self")).code)
	for _, in := range []object{{"id": "", "requestKey": "k"}, {"id": "abc", "requestKey": "k"}, {"id": "1", "requestKey": ""}} {
		denied(t, f.web(f.token, agentRevokePath, in), 400, "AGENT_INVALID")
	}
}

// TestAgentWebScopes 只能选现在就有的。没有账套的人只能选本人资料，也看不到账套。
func TestAgentWebScopes(t *testing.T) {
	f := withAgent(t, templateFixture(t))
	_, code := f.begin(t)
	c := f.clerk(t, "clerk_a", "directory:org:read")
	in := f.allowance(c.token, code, "position:read")
	denied(t, f.web(c.token, agentDecidePath, in), 409, "AGENT_SCOPE_CHANGED")
	in["scopes"], in["bookId"] = []string{"todo:self"}, "999999"
	denied(t, f.web(c.token, agentDecidePath, in), 409, "AGENT_SCOPE_CHANGED")
	// 没有账套授权的人只能选本人资料。
	login, _ := f.member(t, "plain")
	plain := f.as("").call(t, "login", login, 200)["access_token"]
	view := f.web(plain, agentViewPath, object{"userCode": code})
	require.Equal(t, true, view.body["profile"])
	require.Empty(t, view.body["books"])
	in["bookId"] = "1"
	denied(t, f.web(plain, agentDecidePath, in), 409, "AGENT_SCOPE_CHANGED")
	// 只选本人资料时不记账套。
	in["scopes"] = []string{"profile:self"}
	require.Equal(t, 200, f.web(plain, agentDecidePath, in).code)
}

// TestAgentWebRevoke 只能撤销自己的。重复提交结果相同，也只写一条记录。
func TestAgentWebRevoke(t *testing.T) {
	f := withAgent(t, templateFixture(t))
	c := f.clerk(t, "clerk_a", "directory:org:read")
	f.issue(t, c.token, "profile:self")
	token := f.issue(t, f.token, "profile:self")
	theirs, mine := f.tokens(t, c.token)[0]["id"], f.tokens(t, f.token)[0]["id"]
	for _, id := range []any{theirs, "999999"} {
		denied(t, f.web(f.token, agentRevokePath, object{"id": id, "requestKey": "k"}), 404, "AGENT_TOKEN_NOT_FOUND")
	}
	in := object{"id": mine, "requestKey": "stop"}
	first := f.web(f.token, agentRevokePath, in)
	require.Equal(t, first.raw, f.web(f.token, agentRevokePath, in).raw)
	// 已经撤销的再撤销一次，仍返回清单，不再多写记录。
	require.Equal(t, 200, f.web(f.token, agentRevokePath, object{"id": mine, "requestKey": "stop-2"}).code)
	require.Len(t, f.events(t, agenttoken.ActionRevokeSelf), 1)
	f.issue(t, f.token, "profile:self")
	in["id"] = f.tokens(t, f.token)[0]["id"]
	denied(t, f.web(f.token, agentRevokePath, in), 409, "AGENT_REQUEST_CONFLICT")
	refused(t, f.use(token, "me"), 401, "UNAUTHENTICATED")
	require.Equal(t, []any{"ACTIVE"}, f.statuses(t, c.token))
}

// TestAgentWebAdmin 管理员能看能撤销，必须写原因。对方马上失效。
func TestAgentWebAdmin(t *testing.T) {
	f := withAgent(t, templateFixture(t))
	c := f.clerk(t, "clerk_a", "directory:org:read")
	token := f.issue(t, c.token, "todo:self")
	got := f.web(f.token, agentAdminListPath, object{"userId": c.user})
	require.Equal(t, 200, got.code, got.raw)
	require.Equal(t, f.web(c.token, agentListPath, object{}).body, got.body)
	checkAgentRemoval(t, f, c, token)
	denied(t, f.web(f.token, agentAdminListPath, object{"userId": 999999}), 404, "ACCOUNT_NOT_FOUND")
	denied(t, f.web(f.token, agentAdminListPath, object{}), 400, "AGENT_INVALID")
}

// checkAgentRemoval 管理员撤销一次，核对原因、重复提交和对方的令牌。
func checkAgentRemoval(t *testing.T, f *agentBook, c clerk, token string) {
	t.Helper()
	in := object{"userId": c.user, "id": f.tokens(t, c.token)[0]["id"], "requestKey": "stop"}
	for _, reason := range []string{"", " \n", strings.Repeat("字", 501)} {
		in["reason"] = reason
		denied(t, f.web(f.token, agentAdminRevokePath, in), 400, "AGENT_REASON_REQUIRED")
	}
	in["reason"] = " 电脑遗失 "
	// 重复提交返回同样的清单，原因去掉首尾空白再保存。
	first := f.web(f.token, agentAdminRevokePath, in)
	require.Equal(t, []any{200, first.raw}, []any{first.code, f.web(f.token, agentAdminRevokePath, in).raw})
	refused(t, f.use(token, "todos"), 401, "UNAUTHENTICATED")
	row := f.rows(t)[0]
	require.Equal(t, []any{"电脑遗失", int64(1)}, []any{*row.RevokeReason, *row.RevokedBy})
	in["reason"] = "换个原因"
	denied(t, f.web(f.token, agentAdminRevokePath, in), 409, "AGENT_REQUEST_CONFLICT")
	// 账号和令牌对不上时按不存在处理。
	denied(t, f.web(f.token, agentAdminRevokePath, object{"userId": 1, "id": in["id"], "reason": "停用", "requestKey": "x"}), 404, "AGENT_TOKEN_NOT_FOUND")
}

// TestAgentWebAdminForbidden 没有用户管理权限的人不能看也不能撤销，不填原因时也只看到无权限。
func TestAgentWebAdminForbidden(t *testing.T) {
	f := withAgent(t, templateFixture(t))
	f.issue(t, f.token, "profile:self")
	id := f.tokens(t, f.token)[0]["id"]
	// 角色里有用户查看和维护，但没有共同管理资格，与现有用户管理一样拒绝。
	c := f.clerk(t, "clerk_a", "directory:user:read", "directory:user:write")
	denied(t, f.web(c.token, agentAdminListPath, object{"userId": 1}), 403, "ACCOUNT_FORBIDDEN")
	for _, reason := range []string{"停用", ""} {
		denied(t, f.web(c.token, agentAdminRevokePath, object{"userId": 1, "id": id, "reason": reason, "requestKey": "k"}), 403, "ACCOUNT_FORBIDDEN")
	}
	require.Equal(t, []any{"ACTIVE"}, f.statuses(t, f.token))
}

// TestAgentWebInvalidStatus 账号停用后，管理员看到的是已不能用，不是有效。
func TestAgentWebInvalidStatus(t *testing.T) {
	f := withAgent(t, templateFixture(t))
	c := f.clerk(t, "clerk_a", "directory:org:read")
	f.issue(t, c.token, "todo:self")
	f.db.Client.User.UpdateOneID(c.user).SetStatus("DISABLED").ExecX(viewer.NewSystemViewerContext(t.Context()))
	got := f.web(f.token, agentAdminListPath, object{"userId": c.user})
	require.Equal(t, "INVALID", got.body["items"].([]any)[0].(object)["status"])
}

// TestAgentWebEntry 入职专用账号正式入职前，看和允许都拒绝，不计输错次数。入职后只能选本人资料。
func TestAgentWebEntry(t *testing.T) {
	staff, access := entryAccount24(t, true)
	f := withAgent(t, staff)
	_, code := f.begin(t)
	in := object{"userCode": "BBBB-BBBB", "decision": "ALLOW", "scopes": []string{"profile:self"}, "days": 30, "requestKey": "k"}
	for range 6 {
		denied(t, f.web(staff.token, agentViewPath, object{"userCode": "BBBB-BBBB"}), 403, "AGENT_ENTRY_ONLY")
		denied(t, f.web(staff.token, agentDecidePath, in), 403, "AGENT_ENTRY_ONLY")
	}
	// 正式入职以后只能选本人资料，之前那些次都没有计入输错。
	hireAgent(t, f, *access.BindingID)
	view := f.web(staff.token, agentViewPath, object{"userCode": code})
	require.Equal(t, 200, view.code, view.raw)
	require.Equal(t, true, view.body["profile"])
	require.Empty(t, view.body["books"])
	in["userCode"], in["scopes"], in["bookId"] = code, []string{"todo:self"}, fmt.Sprint(access.BookID)
	denied(t, f.web(staff.token, agentDecidePath, in), 409, "AGENT_SCOPE_CHANGED")
	token := f.issue(t, staff.token, "profile:self")
	require.Equal(t, 200, f.use(token, "me").code)
	// 离职以后没有在职工作，令牌认得人，但读不到资料。
	leaveAgent(t, f)
	refused(t, f.use(token, "me"), 403, "FORBIDDEN")
}

// hireAgent 给绑定的员工建一份今天有效的工作。主职和雇佣期间在同一事务里核对，所以一起写。
func hireAgent(t *testing.T, f *agentBook, binding int64) {
	t.Helper()
	ctx, from := viewer.NewSystemViewerContext(t.Context()), time.Now().UTC().AddDate(-1, 0, 0).Truncate(24*time.Hour)
	tx, err := f.db.Client.Tx(ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	key, rev := tx.HcmPersonBinding.GetX(ctx, binding).PersonKey, tx.HcmRevision.Query().FirstX(ctx)
	p := tx.HcmPerPerson.Create().SetTenantID(1).SetOriginBookID(rev.BookID).SetRevisionID(rev.ID).SetPersonKey(key).SetPersonNo(key).
		SetDisplayName("合成员工").SetState("ACTIVE").SetNote("").SetProofRef("proof").SaveX(ctx)
	// 任职、主职和状态要同一事务写入，数据库会一起核对。
	job := tx.HcmPerEmployment.Create().SetTenantID(1).SetOriginBookID(rev.BookID).SetRevisionID(rev.ID).SetEmploymentNo("agent-job").SetPersonID(p.ID).
		SetEmployerKey("co1").SetRelationKind("FULL").SetRelationProof("proof").SetLastEventID(rev.ID).SetValidFrom(from).SetHiredOn(from).SaveX(ctx)
	org := tx.OrgUnit.Query().Order(byID).FirstX(ctx)
	tx.HcmPerSegment.Create().SetTenantID(1).SetValidFrom(from).SetOriginBookID(rev.BookID).SetRevisionID(rev.ID).SetSegmentNo("agent-seg").SetEmploymentID(job.ID).
		SetKind("PRIMARY").SetOrgID(int64(org.ID)).SetWorksiteKey("shop").SetSiteZone("Asia/Shanghai").SetPositionKey("front").SetShareKey("share").
		SetFte("1").SetQuotaKey("quota").SetOccupancyKey("unit").SetPayGroup("g").SetPayorKey("p").SetCurrency("CNY").SetProofRef("proof").SetSeatExempt(false).ExecX(ctx)
	tx.HcmPerTerm.Create().SetTenantID(1).SetOriginBookID(rev.BookID).SetRevisionID(rev.ID).SetEmploymentID(job.ID).SetAxis("STATUS").SetValueKey("REGULAR").
		SetProofRef("proof").SetValidFrom(from).ExecX(ctx)
	require.NoError(t, tx.Commit())
}

// leaveAgent 让唯一的工作昨天结束。
func leaveAgent(t *testing.T, f *agentBook) {
	t.Helper()
	ctx, until := viewer.NewSystemViewerContext(t.Context()), time.Now().UTC().AddDate(0, 0, -2).Truncate(24*time.Hour)
	tx, err := f.db.Client.Tx(ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	tx.HcmPerEmployment.Update().SetValidUntil(until).ExecX(ctx)
	tx.HcmPerSegment.Update().SetValidUntil(until).ExecX(ctx)
	require.NoError(t, tx.Commit())
}
