// 通过真实账号路由和隔离账套验证初始管理人经核准的首次本人关联。
package server_test

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/adminscope"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/app/admin/service/internal/data/ent/role"
	"go-wind-admin/pkg/entgo/viewer"
)

// firstLinkCase 以当前管理账号的稳定键发布两份独立的核准记录。
func firstLinkCase(t *testing.T) (*allocationCase, object) {
	t.Helper()
	c := &allocationCase{fixture: accountFixture(t)}
	catalog(t, c.fixture, "first")
	c.source = c.storeCatalog(t)
	c.source["managers"].([]object)[0]["personKey"] = "m1"
	c.publish(t)
	// 客户端输入只有身份版本和人员键，保留条件来自服务端。
	row := detail(t, c.fixture, c.call(t, "me", nil, 200))
	in := actionInput(row, "BIND")
	in["personKey"] = "m1"
	return c, in
}

// TestFirstLinkHTTP 首次关联保留原管理资格，令旧预览、访问会话和续期会话同时失效。
func TestFirstLinkHTTP(t *testing.T) {
	c, in := firstLinkCase(t)
	ctx := viewer.NewSystemViewerContext(t.Context())
	original := c.db.Client.HcmAssignment.Query().OnlyX(ctx)
	scope := c.db.Client.HcmMemberScope.Query().OnlyX(ctx)
	old := c.call(t, "login", c.login, 200)
	stale := confirmInput(t, c.fixture, newAccountInput(t, c.fixture))
	// 预览只说明保留结果，不提前改动当前关联或权限。
	cmd := firstLinkPreview(t, c.fixture, in)
	if c.db.Client.HcmPersonBinding.Query().ExistX(ctx) {
		t.Fatal("预览提前建立了人员关联")
	}
	result := c.call(t, changePath, cmd, 200)
	verifyFirstLinkSession(t, c.fixture, old, result)
	c.call(t, changePath, stale, 409)
	verifyFirstLinkRows(t, c.fixture, original, scope)
	verifyFirstLinkAudit(t, c.fixture)
}

// firstLinkPreview 终止的分配数不能误计保留的原管理分配。
func firstLinkPreview(t *testing.T, f *fixture, in object) object {
	t.Helper()
	view := f.call(t, previewPath, in, 200)
	// 不接受客户端选择保留权限，预览响应应明确通知本人重新登录。
	if view["preservesAdmin"] != true || view["assignments"] != "0" || view["delegations"] != "0" ||
		view["invalidateSessions"] != true || view["nextPerson"] != "m1" {
		t.Fatal("预览没有准确区分保留权限和终止分配")
	}
	return object{"requestKey": in["requestKey"], "action": in["action"], "ticket": view["ticket"], "id": in["id"]}
}

// verifyFirstLinkSession 重新认证后本人仍可管理，换绑与解绑仍受最后管理人保护。
func verifyFirstLinkSession(t *testing.T, f *fixture, old, result object) {
	t.Helper()
	f.call(t, "me", nil, 401)
	invalidSessions(t, f, []object{old})
	f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
	assertAdminCodes(t, f)
	row := detail(t, f, result)
	// 回执和详情均反映新一代已关联身份。
	if result["bound"] != true || result["version"] != "2" || row["version"] != "2" ||
		row["personKey"] != "m1" || row["assignments"] != "1" {
		t.Fatal("重新登录后账号关联或原管理资格错误")
	}
	rebind := actionInput(row, "REBIND")
	rebind["personKey"] = "m2"
	f.call(t, previewPath, rebind, 409)
	f.call(t, previewPath, actionInput(row, "UNBIND"), 409)
}

// verifyFirstLinkRows 逐项检查分配、真实关联及其原有成员范围，确保没有续期或新增授权。
func verifyFirstLinkRows(t *testing.T, f *fixture, original *ent.HcmAssignment, scope *ent.HcmMemberScope) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	db := f.db.Client
	binding := db.HcmPersonBinding.Query().OnlyX(ctx)
	got := db.HcmAssignment.Query().OnlyX(ctx)
	// 管理分配保持原始标识与期限，只增加绑定引用及修订。
	if binding.UserID != original.AssignedBy || binding.PersonKey != "m1" || binding.EvidenceRef != "m1first" ||
		got.BindingID == nil || *got.BindingID != binding.ID || got.Version != original.Version+1 ||
		got.ID != original.ID || got.RoleID != original.RoleID || got.MembershipID != original.MembershipID ||
		!got.ValidFrom.Equal(original.ValidFrom) || !got.ValidUntil.Equal(original.ValidUntil) || got.RevokedAt != nil {
		t.Fatal("首次关联没有精确更新原管理分配")
	}
	// 不得重写既有范围或额外增加平台角色。
	if db.HcmMemberScope.Query().OnlyX(ctx).String() != scope.String() || db.MembershipRole.Query().CountX(ctx) != 1 {
		t.Fatal("首次关联改变了原有权限范围")
	}
}

// verifyFirstLinkAudit 保留标记可从已提交的唯一审计中查到。
func verifyFirstLinkAudit(t *testing.T, f *fixture) {
	t.Helper()
	checkEvents(t, f, 1, f.login)
	ctx := viewer.NewSystemViewerContext(t.Context())
	db := f.db.Client
	event := db.HcmEvent.Query().OnlyX(ctx)
	var data object
	ensure(t, json.Unmarshal(event.Details, &data))
	// 保留分配与终止分配的统计不能混淆。
	if event.EventCode != "ACCOUNT_BIND" || data["preservesAdmin"] != true || data["assignments"] != float64(0) ||
		db.HcmTenantGuard.Query().OnlyX(ctx).Version != 2 {
		t.Fatal("没有准确记录首次本人关联和权限保留")
	}
}

// TestFirstLinkEvidenceHTTP 同名他人、跨账套目录和预览后核准撤换均不允许保留。
func TestFirstLinkEvidenceHTTP(t *testing.T) {
	c, in := firstLinkCase(t)
	in["personKey"] = "m2"
	c.call(t, previewPath, in, 409)
	in["personKey"] = "m1"
	cmd := confirmInput(t, c.fixture, in)
	// 即使管理人未变，目录换版也必须重新核对。
	c.source["version"] = "v2"
	c.publish(t)
	c.call(t, changePath, cmd, 409)
	// 管理人登记已撤换，原票和新预览均不再具备保留条件。
	c.source["managers"].([]object)[0]["personKey"] = "m2"
	c.publish(t)
	c.call(t, changePath, cmd, 409)
	c.call(t, previewPath, in, 409)
	assertFirstLinkBook(t, c, in)
}

// assertFirstLinkBook 另一账套的登记不能补足当前账套管理人的证据。
func assertFirstLinkBook(t *testing.T, c *allocationCase, in object) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	book := c.db.Client.HcmBook.Query().OnlyX(ctx)
	c.source["bookId"] = fmt.Sprint(book.ID + 1)
	c.source["managers"].([]object)[0]["personKey"] = "m1"
	c.publish(t)
	c.call(t, previewPath, in, 409)
	// 拒绝后原管理身份继续有效，且不记成功事件。
	if detail(t, c.fixture, in)["version"] != "1" || c.db.Client.HcmPersonBinding.Query().ExistX(ctx) {
		t.Fatal("跨账套或已撤换的证据改变了管理员身份")
	}
	checkEvents(t, c.fixture, 0, c.login)
}

// TestFirstLinkHistoryHTTP 历史人员关联即使已经结束也不再属于初始化身份。
func TestFirstLinkHistoryHTTP(t *testing.T) {
	c, in := firstLinkCase(t)
	cmd := confirmInput(t, c.fixture, in)
	ctx := viewer.NewSystemViewerContext(t.Context())
	a := c.db.Client.HcmAssignment.Query().OnlyX(ctx)
	c.db.Client.HcmPersonBinding.Create().SetUserID(a.AssignedBy).SetPersonKey("m1").SetEvidenceRef("prior").
		SetBoundAt(time.Now().Add(-2 * time.Hour)).SetEndedAt(time.Now().Add(-time.Hour)).ExecX(ctx)
	// 新旧请求都须检查已结束的历史行。
	c.call(t, changePath, cmd, 409)
	c.call(t, previewPath, in, 409)
	if c.db.Client.HcmPersonBinding.Query().OnlyX(ctx).EndedAt == nil {
		t.Fatal("历史人员关联被恢复")
	}
}

// TestFirstLinkExtraGrantHTTP 同一成员有预约业务分配或其他账套分配时，不能借首次关联继承。
func TestFirstLinkExtraGrantHTTP(t *testing.T) {
	c, in := firstLinkCase(t)
	cmd := confirmInput(t, c.fixture, in)
	ctx := viewer.NewSystemViewerContext(t.Context())
	db := c.db.Client
	a := db.HcmAssignment.Query().OnlyX(ctx)
	rid := db.Role.Query().Where(role.CodeNEQ("platform:admin")).FirstIDX(ctx)
	db.HcmAssignment.Create().SetTenantID(a.TenantID).SetBookID(a.BookID).SetRoleID(int64(rid)).
		SetMembershipID(a.MembershipID).SetAssignedBy(a.AssignedBy).SetValidFrom(time.Now().Add(time.Hour)).
		SetValidUntil(a.ValidUntil).SetReason("预约业务角色").ExecX(ctx)
	// 确认时新出现的分配不能静默清退或默许继承。
	c.call(t, changePath, cmd, 409)
	c.call(t, previewPath, in, 409)
	verifyOtherBookGrant(t, c, in, a)
}

// verifyOtherBookGrant 其他账套的预约分配使账号超出当前管理员可办理范围。
func verifyOtherBookGrant(t *testing.T, c *allocationCase, in object, a *ent.HcmAssignment) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	db := c.db.Client
	book := db.HcmBook.Create().SetTenantID(a.TenantID).SetCode("another").SetName("其他账套").
		SetTimeZone("Asia/Shanghai").SetStatus("ENABLED").SaveX(ctx)
	db.HcmAssignment.Create().SetTenantID(a.TenantID).SetBookID(book.ID).SetRoleID(a.RoleID).
		SetMembershipID(a.MembershipID).SetAssignedBy(a.AssignedBy).SetValidFrom(time.Now().Add(time.Hour)).
		SetValidUntil(a.ValidUntil).SetReason("其他账套的预约").ExecX(ctx)
	c.call(t, previewPath, in, 404)
	// 不得产生额外身份或审计事件。
	if db.HcmPersonBinding.Query().ExistX(ctx) || db.HcmEvent.Query().ExistX(ctx) {
		t.Fatal("跨账套分配被继承")
	}
}

// TestFirstLinkHandoverHTTP 管理员并存时首次核准本人仍保留原分配，替他人办理仍按普通规则清退。
func TestFirstLinkHandoverHTTP(t *testing.T) {
	c, in := firstLinkCase(t)
	ctx := viewer.NewSystemViewerContext(t.Context())
	original := c.db.Client.HcmAssignment.Query().OnlyX(ctx)
	row, _ := onboard(t, c.fixture)
	assignAdmin(t, c.fixture, row)
	// 本人预览必须准确反映保留，再核对替他人办理的原有断言。
	cmd := firstLinkPreview(t, c.fixture, in)
	in = actionInput(row, "BIND")
	in["personKey"] = "m1"
	view := c.call(t, previewPath, in, 200)
	if view["preservesAdmin"] != false || view["assignments"] != "1" {
		t.Fatal("替他人绑定时保留了原管理权")
	}
	verifySharedAdmin(t, c.fixture, original, cmd)
}

// verifySharedAdmin 实际确认后原管理人保留既有期限，另一管理人的分配不受影响。
func verifySharedAdmin(t *testing.T, f *fixture, original *ent.HcmAssignment, cmd object) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	db := f.db.Client
	other := db.HcmAssignment.Query().Where(hcmassignment.IDNEQ(original.ID)).OnlyX(ctx)
	f.call(t, changePath, cmd, 200)
	f.call(t, "me", nil, 401)
	f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
	got := db.HcmAssignment.GetX(ctx, original.ID)
	// 重新认证后仍可管理，仅原分配挂到新身份。
	if detail(t, f, cmd)["assignments"] != "1" || got.BindingID == nil || *got.BindingID != db.HcmPersonBinding.Query().OnlyIDX(ctx) ||
		!got.ValidUntil.Equal(original.ValidUntil) || !got.ValidFrom.Equal(original.ValidFrom) ||
		db.HcmAssignment.GetX(ctx, other.ID).String() != other.String() || db.HcmAssignment.Query().CountX(ctx) != 2 {
		t.Fatal("并存管理人首次关联改变了原期限或另一管理人的分配")
	}
}

// TestFirstLinkApprovalSwitchHTTP 即使存在完整接替者，预览后也不能在保留与清退之间静默切换。
func TestFirstLinkApprovalSwitchHTTP(t *testing.T) {
	c, in := firstLinkCase(t)
	row, _ := onboard(t, c.fixture)
	assignAdmin(t, c.fixture, row)
	keep := confirmInput(t, c.fixture, in)
	// 目录版本未变但本人核准已经撤换，原保留票据失效。
	c.source["managers"].([]object)[0]["personKey"] = "m2"
	c.publish(t)
	c.call(t, changePath, keep, 409)
	clear := confirmInput(t, c.fixture, in)
	// 核准恢复后，普通清退预览也不能被当成保留票据。
	c.source["managers"].([]object)[0]["personKey"] = "m1"
	c.publish(t)
	c.call(t, changePath, clear, 409)
	if detail(t, c.fixture, in)["version"] != "1" {
		t.Fatal("核准撤换后仍改变了账号身份")
	}
	checkEvents(t, c.fixture, 1, c.login)
}

// TestFirstLinkScheduledRevocationHTTP 原管理员已预约撤销时，核验本人不取消或延后撤销。
func TestFirstLinkScheduledRevocationHTTP(t *testing.T) {
	c, in := firstLinkCase(t)
	ctx := viewer.NewSystemViewerContext(t.Context())
	db := c.db.Client
	cutoff := time.Now().UTC().Add(time.Hour).Truncate(time.Second)
	original := db.HcmAssignment.Query().OnlyX(ctx)
	row, _ := onboard(t, c.fixture)
	assignAdmin(t, c.fixture, row)
	// 管理人并存期间给原分配设置明确撤销时刻。
	original = db.HcmAssignment.UpdateOneID(original.ID).SetRevokedAt(cutoff).AddVersion(1).SaveX(ctx)
	verifySharedAdmin(t, c.fixture, original, firstLinkPreview(t, c.fixture, in))
	got := db.HcmAssignment.GetX(ctx, original.ID)
	if got.RevokedAt == nil || !got.RevokedAt.Equal(cutoff) {
		t.Fatal("原预约撤销时刻被改变")
	}
	verifyFirstLinkCutoff(t, c.fixture, got, cutoff)
}

// verifyFirstLinkCutoff 从预约撤销的精确时刻起，原管理员不再覆盖，接替者依然有效。
func verifyFirstLinkCutoff(t *testing.T, f *fixture, got *ent.HcmAssignment, cutoff time.Time) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	windows, err := adminscope.Timeline(ctx, f.db.Client, uint32(got.TenantID), cutoff)
	ensure(t, err)
	// 此例只有一个账套和两名管理人，撤销后只剩另一人的完整时段。
	if len(windows) != 1 || int64(windows[0].UserID) == got.AssignedBy || !windows[0].Start.Equal(cutoff) {
		t.Fatal("首次本人关联改变了预约交接后的实际管理时段")
	}
}

// TestFirstLinkRaceHTTP 两张预览同时办理本人关联，只能成功一次。
func TestFirstLinkRaceHTTP(t *testing.T) {
	c, in := firstLinkCase(t)
	one := confirmInput(t, c.fixture, in)
	next := actionInput(detail(t, c.fixture, in), "BIND")
	next["personKey"] = "m1"
	two := confirmInput(t, c.fixture, next)
	compete(t, c.fixture, c.fixture, []object{one, two})
	verifyFirstLinkAudit(t, c.fixture)
	ctx := viewer.NewSystemViewerContext(t.Context())
	// 关联引用与分配引用必须一一对应。
	assignment := c.db.Client.HcmAssignment.Query().OnlyX(ctx)
	if assignment.BindingID == nil || *assignment.BindingID != c.db.Client.HcmPersonBinding.Query().OnlyIDX(ctx) {
		t.Fatal("两次确认产生了额外身份或分配")
	}
}
