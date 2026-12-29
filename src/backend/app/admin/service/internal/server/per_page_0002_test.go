// 页面发单使用真实授权、命令、加密仓储和独立测试库。
package server_test

import (
	"crypto/rand"
	"github.com/stretchr/testify/require"
	binding "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/directory"
	"testing"
)

// TestPERPage0002Issue 单独发起无须自编登记号，重试与冲突都不得新增记录。
func TestPERPage0002Issue(t *testing.T) {
	x := startFormal0037(t)
	x.manager0037(t)
	db, ctx := x.db.Client, x.ctx
	users, regs, cases := db.User.Query().CountX(ctx), db.HcmPerRegistration.Query().CountX(ctx), db.HcmCase.Query().CountX(ctx)
	// 直接发起并回放原请求。
	q := issueBody34(x, "")
	delete(q, "registration")
	got := x.reader.call(t, issuePath, q, 200)
	require.Regexp(t, "^[1-9][0-9]+$", got["registration"])
	require.Equal(t, got, x.reader.call(t, issuePath, q, 200))
	// 同号异义和重复开户均拒绝。
	q["terms"].(object)["amount"] = "6400"
	x.reader.call(t, issuePath, q, 409)
	q["requestId"] = rand.Text()
	x.reader.call(t, issuePath, q, 409)
	require.Equal(t, users+1, db.User.Query().CountX(ctx))
	require.Equal(t, regs+1, db.HcmPerRegistration.Query().CountX(ctx))
	require.Equal(t, cases+1, db.HcmCase.Query().CountX(ctx))
}

// TestPERPage0002Login 没有办理权不查账号，其他人占用不回传任何用户资料。
func TestPERPage0002Login(t *testing.T) {
	x := startFormal0037(t)
	x.manager0037(t)
	const path = "enterprise-personnel/drafts/login"
	q := object{"store": "4001", "login": x.person.Login}
	// 无权门店也不能通过发单试探。
	bad := issueBody34(x, "")
	delete(bad, "registration")
	bad["terms"].(object)["store"] = "4999"
	x.reader.call(t, issuePath, bad, 403)
	q["store"] = "4999"
	x.reader.call(t, path, q, 403)
	// 有权的调用只返回枚举。
	q["store"] = "4001"
	require.Equal(t, object{"state": "NONE"}, x.reader.call(t, path, q, 200))
	q["login"] = managerLogin23(t, x)
	require.Equal(t, object{"state": "TAKEN"}, x.reader.call(t, path, q, 200))
}

// TestPERPage0002Posts 按权限、门店和日期批量返回岗位与可选项。
func TestPERPage0002Posts(t *testing.T) {
	x := startFormal0037(t)
	x.manager0037(t)
	const path = "enterprise-personnel/drafts/posts"
	q := object{"store": "4001", "company": "co1", "day": x.day, "employment": "LABOR", "page": 1}
	out := x.reader.call(t, path, q, 200)
	require.EqualValues(t, 1, out["total"])
	items := out["items"].([]any)
	require.Len(t, items, 1)
	// 名称和编制必须来自同一有效岗位。
	p := items[0].(object)
	require.Equal(t, "post1", p["position"])
	require.EqualValues(t, 4, p["limit"])
	require.True(t, p["canExempt"].(bool))
	require.NotEmpty(t, p["positionName"])
	require.NotEmpty(t, out["groups"])
	require.Empty(t, p["suggested"])
	// 跨门店拒绝，不能透露总数。
	q["store"] = "4999"
	x.reader.call(t, path, q, 403)
}

// TestPERPage0002Existing 仅本店已核本人能分辨账号是否停用。
func TestPERPage0002Existing(t *testing.T) {
	x := startFormal0037(t)
	db, ctx, id := x.db.Client, x.ctx, x.checkerHR.User.UserID
	person := db.HcmPersonBinding.Query().Where(binding.UserID(int64(id)), binding.EndedAtIsNil()).OnlyX(ctx)
	login := *db.User.GetX(ctx, id).Username
	in := issueInput23{Key: rand.Text(), Login: login, Name: x.person.Name, Company: x.person.Company}
	seedVerifiedSubject23(t, x, person.PersonKey, in)
	const path = "enterprise-personnel/drafts/login"
	q := object{"store": "4001", "login": login, "registration": in.Key}
	require.Equal(t, object{"state": "EXISTING"}, x.reader.call(t, path, q, 200))
	db.User.UpdateOneID(id).SetStatus(user.StatusDisabled).ExecX(ctx)
	require.Equal(t, object{"state": "DISABLED"}, x.reader.call(t, path, q, 200))
	// 其他门店的已核登记不能当作本门店的依据。
	foreign := directory.NewEntryRegistrationDigests(directory.EntryRegistrationDigestInput{Tenant: 1, Book: x.book.ID, Company: in.Company, Store: "4999", Key: in.Key})
	db.HcmPerRegistration.Update().SetScopeDigest(foreign.Scope).ExecX(ctx)
	require.Equal(t, object{"state": "TAKEN"}, x.reader.call(t, path, q, 200))
}

// TestPERPage0002Duplicate 同一已核主体换登录名重发时，原在办单继续生效。
func TestPERPage0002Duplicate(t *testing.T) {
	x := startFormal0037(t)
	x.manager0037(t)
	first := issueBody34(x, seedRegistration23(t, x))
	other := "entry" + rand.Text()
	second := issueBody34(x, seedRegistration23For(t, x, other, x.person.Name))
	second["login"] = other
	got := x.reader.call(t, issuePath, first, 200)
	out := x.reader.call(t, issuePath, second, 409)
	require.Equal(t, "PER_CONFLICT", out["reason"])
	require.Contains(t, out["message"], got["caseId"])
}

// TestPERPage0002SuggestedIssue 无号发起时页面选中的上级必须按建议岗位重查。
func TestPERPage0002SuggestedIssue(t *testing.T) {
	x := startFormal0037(t)
	importPost59(t, x)
	q := issueBody34(x, "")
	delete(q, "registration")
	q["terms"].(object)["position"] = "post2"
	q["terms"].(object)["supervisor"] = x.supervisor
	got := x.reader.call(t, issuePath, q, 200)
	require.NotEmpty(t, got["registration"])
}

// TestPERPage0002Many 多位当日有效上级只返回候选，不替经办人选择。
func TestPERPage0002Many(t *testing.T) {
	x := startFormal0037(t)
	x.manager0037(t)
	second := openSecondManager34(t, x)
	x.db.Client.HcmPerPostVersion.Update().SetReportsTo("post1").ExecX(x.ctx)
	body := object{"store": "4001", "company": "co1", "day": x.day}
	out := x.reader.call(t, "enterprise-personnel/drafts/posts", body, 200)
	row := out["items"].([]any)[0].(object)
	require.True(t, row["chooseSupervisor"].(bool))
	require.Empty(t, row["supervisor"])
	require.ElementsMatch(t, []any{x.supervisor, second}, row["suggested"])
}

// TestPERPage0002PostScope 名册上核算公司与雇主不一致的岗位不能用于该公司发单。
func TestPERPage0002PostScope(t *testing.T) {
	x := startFormal0037(t)
	x.manager0037(t)
	x.db.Client.HcmPerPostVersion.UpdateOneID(x.post).SetCompanyKey("co2").ExecX(x.ctx)
	body := object{"store": "4001", "company": "co1", "day": x.day}
	out := x.reader.call(t, "enterprise-personnel/drafts/posts", body, 200)
	require.Empty(t, out["items"])
	require.Empty(t, out["total"])
}
