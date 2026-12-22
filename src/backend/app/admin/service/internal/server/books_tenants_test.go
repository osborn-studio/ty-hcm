// 通过真实 Kratos 路由和隔离 PostgreSQL 核对跨客户数据边界及受任首管的账套范围。
package server_test

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/tx7do/go-utils/crypto"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmmemberscope"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/provision"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestBookTenants 同一服务承载集团甲与单体企业乙，各自登录后只能访问本企业目录和账套。
func TestBookTenants(t *testing.T) {
	a := bookFixture(t)
	approvals := approvedOpening(t, a)
	a.token = a.call(t, "login", a.login, 200)["access_token"].(string)
	role, user, _ := bookReader(t, a)
	b, receipt := secondCustomer(t, a)
	// 两个首管尝试打开对方的账套、组织分支和账号。
	checkTenantBooks(t, a, "1", 3)
	checkTenantBooks(t, b, strconv.FormatInt(receipt.InitialBookID, 10), 0)
	a.call(t, "books/select", object{"bookId": fmt.Sprint(receipt.InitialBookID)}, 403)
	b.call(t, "books/select", object{"bookId": "1"}, 403)
	b.call(t, "books", bookPayload(approvals[0], "FOREIGN"), 403)
	a.call(t, fmt.Sprintf("org-units?all=true&orgUnitId=%d", receipt.RootOrgID), nil, 404)
	b.call(t, "org-units?all=true&orgUnitId=1", nil, 404)
	a.call(t, fmt.Sprintf("%s/%d", listPath, receipt.AdminUserID), nil, 404)
	b.call(t, fmt.Sprintf("%s/%.0f", listPath, user["id"]), nil, 404)
	checkTenantDirectory(t, b, receipt)
	checkForeignChange(t, a, b, role)
}

// secondCustomer 通过平台正式开通流程建立独立企业，并以新首管凭据登录。
func secondCustomer(t *testing.T, a *fixture) (*fixture, provision.Receipt) {
	t.Helper()
	now := time.Now().UTC()
	in := provision.Input{CustomerKey: "tenant-b", Name: "乙单体公司", Kind: "SINGLE", TimeZone: "Asia/Shanghai",
		BookCode: "initial", BookName: "企业乙账套", Username: "second_admin", AdminName: "企业乙管理员",
		PersonKey: "verified-second", Password: rand.Text(), From: now.Add(-time.Hour), Until: now.Add(24 * time.Hour),
		RequestKey: rand.Text(), Operator: "reviewer", Evidence: "review-002"}
	receipt, err := provision.Apply(t.Context(), a.db.Client, in)
	ensure(t, err)
	encrypted, err := crypto.AesEncrypt([]byte(in.Password), []byte(a.key), []byte(a.key))
	ensure(t, err)
	login := object{"username": in.Username, "password": base64.StdEncoding.EncodeToString(encrypted), "grant_type": "password"}
	b := *a
	b.token = ""
	b.token = b.call(t, "login", login, 200)["access_token"].(string)
	return &b, receipt
}

// checkTenantBooks 同时验证唯一管理资格、当前选账及可使用的审批数量。
func checkTenantBooks(t *testing.T, f *fixture, id string, approvals int) {
	t.Helper()
	out := f.call(t, "books", nil, 200)
	items, _ := out["items"].([]any)
	openings, _ := out["openings"].([]any)
	if len(items) != 1 || out["selectedId"] != id || items[0].(object)["id"] != id || items[0].(object)["admin"] != true {
		t.Fatal("当前账套或管理资格与核准不符")
	}
	if len(openings) != approvals {
		t.Fatalf("应有 %d 项开账审批，实际 %d 项", approvals, len(openings))
	}
}

// onlyDirectoryRows 未分页的统计和值都须只包含当前可见目录。
func onlyDirectoryRows(t *testing.T, f *fixture, path string, count int) []any {
	t.Helper()
	result := f.call(t, path+"?all=true", nil, 200)
	items, _ := result["items"].([]any)
	if result["total"] != strconv.Itoa(count) || len(items) != count {
		t.Fatalf("%s 期望 %d 行，统计 %v 行，返回 %d 行", path, count, result["total"], len(items))
	}
	return items
}

// checkTenantDirectory 乙企业只有自己的根、首管和四个预设，不继承甲企业的业务范围及自定义角色。
func checkTenantDirectory(t *testing.T, b *fixture, receipt provision.Receipt) {
	t.Helper()
	user := onlyDirectoryRows(t, b, "users", 1)[0].(object)
	root := onlyDirectoryRows(t, b, "org-units", 1)[0].(object)
	if user["id"] != float64(receipt.AdminUserID) || root["id"] != float64(receipt.RootOrgID) || root["name"] != "乙单体公司" {
		t.Fatal("企业乙的账号或组织根与开通记录不符")
	}
	presets := map[string]bool{"platform:admin": true, "hcm:management": true, "hcm:hr": true, "hcm:employee": true}
	for _, item := range onlyDirectoryRows(t, b, "roles", 4) {
		row := item.(object)
		code := row["code"].(string)
		if !presets[code] || row["protected"] != true {
			t.Fatalf("企业乙出现非预设、重复或未保护的角色 %s", code)
		}
		delete(presets, code)
	}
	checkNoBusinessScope(t, b)
}

// checkForeignChange 企业乙提交企业甲的真实角色和用户版本不能改写共享目录。
func checkForeignChange(t *testing.T, a, b *fixture, role object) {
	t.Helper()
	onlyDirectoryRows(t, a, "users", 2)
	onlyDirectoryRows(t, a, "roles", 5)
	onlyDirectoryRows(t, a, "org-units", 3)
	b.putDirectory(t, fmt.Sprint("roles/", role["id"]), dirUpdate(role, "name", "跨企业改名"), 409)
	row := memberEntry(t, a, "roles", role["id"])
	members := row["memberIds"].([]any)
	if row["code"] != "reading" || row["name"] != "组织查看员" || len(members) != 1 {
		t.Fatal("企业甲自定义角色或成员受到跨企业操作影响")
	}
	user := memberEntry(t, a, "users", members[0])
	b.putDirectory(t, fmt.Sprint("users/", user["id"]), dirUpdate(user, "realname", "跨企业改名"), 409)
	if memberEntry(t, a, "users", user["id"])["realname"] != "查看员" {
		t.Fatal("企业甲用户受到跨企业操作影响")
	}
}

// checkNoBusinessScope 管理资格不附带额外的业务明细授权。
func checkNoBusinessScope(t *testing.T, f *fixture) {
	t.Helper()
	scopes := f.call(t, allocationMine, nil, 200)
	items, _ := scopes["items"].([]any)
	if scopes["total"] != "0" || len(items) != 0 {
		t.Fatal("首管意外获得业务范围")
	}
}

// TestBookDistinctAdmin 由集团首管为另一真实成员开品牌账套，双方不继承对方的管理资格。
func TestBookDistinctAdmin(t *testing.T) {
	a := bookFixture(t)
	approval := approvedOpening(t, a)[0]
	a.token = a.call(t, "login", a.login, 200)["access_token"].(string)
	_, user, login := bookReader(t, a)
	member := approveRecipient(t, a, approval, user)
	opened := a.call(t, "books", bookPayload(approval, "BRAND-A"), 200)
	if opened["admin"] == true {
		t.Fatal("开账回执误授予操作者管理资格")
	}
	// 受任人重新登录时仅获得自己核准的子账套。
	child := *a
	child.token = ""
	child.token = child.call(t, "login", login, 200)["access_token"].(string)
	checkTenantBooks(t, a, "1", 0)
	checkTenantBooks(t, &child, opened["id"].(string), 0)
	checkDistinctViews(t, a, &child, opened)
	checkRecipientGrant(t, a, member, opened["id"].(string))
}

// bookReader 通过企业生命周期办理查看员，沿用原组织菜单与目录成员分配。
func bookReader(t *testing.T, f *fixture) (object, object, object) {
	t.Helper()
	draft := bookRoleAction(t, f, object{"action": "CREATE", "name": "组织查看员", "code": "reading", "description": "核对企业组织"})
	enabled := bookRoleAction(t, f, object{"action": "ENABLE", "id": draft["id"], "expectedVersion": draft["version"]})
	// 保留原权限树及首项断言，使用目录版本提交唯一的权限掩码。
	items := f.call(t, "permissions?all=true", nil, 200)["items"].([]any)
	if len(items) != 8 || items[0].(object)["code"] != "directory:org:read" {
		t.Fatal("权限树或组织菜单异常")
	}
	row := memberEntry(t, f, "roles", enabled["id"])
	change := dirUpdate(row, "permissionIds", []any{items[0].(object)["id"]})
	rec := f.putDirectory(t, fmt.Sprint("roles/", row["id"]), change, 200)
	// 复用测试凭据生成器，企业自定义角色只绑定本企业成员。
	login := object{"username": "org_reader", "password": newAccountInput(t, f)["password"], "grant_type": "password"}
	user := object{"username": login["username"], "password": login["password"], "realname": "查看员", "roleIds": []any{rec["id"]}, "status": "NORMAL"}
	return rec, f.call(t, "users", object{"data": user, "requestKey": rand.Text()}, 200), login
}

// bookRoleAction 新建和启用均以独立请求号及锁内核准版本确认。
func bookRoleAction(t *testing.T, f *fixture, input object) object {
	t.Helper()
	input["requestKey"] = rand.Text()
	input["guardVersion"] = f.call(t, definitions+"/preview", input, 200)["guardVersion"]
	return f.call(t, definitions+"/apply", input, 200)
}

// approveRecipient 使用新成员的真实账号、成员编号和当前代次，替换本用例的批准目录。
func approveRecipient(t *testing.T, f *fixture, approval, user object) uint32 {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), f.db.Client
	id := uint32(user["id"].(float64))
	mid := db.Membership.Query().Where(membership.UserID(id), membership.TenantID(1)).OnlyIDX(ctx)
	epoch := db.HcmAccountEpoch.GetX(ctx, int64(id)).Version
	approval["adminId"], approval["adminMemberId"], approval["adminEpoch"] = id, mid, epoch
	raw, err := json.Marshal([]object{approval})
	ensure(t, err)
	path := filepath.Join(t.TempDir(), "recipient.json")
	ensure(t, os.WriteFile(path, raw, 0600))
	t.Setenv("PLAT_BOOK_APPROVAL_FILE", path)
	return mid
}

// checkDistinctViews 汇总账套仅保留汇总组织视图，子账套不返回其他组织或共用目录明细。
func checkDistinctViews(t *testing.T, a, child *fixture, opened object) {
	t.Helper()
	a.call(t, "books/select", object{"bookId": opened["id"]}, 403)
	child.call(t, "books/select", object{"bookId": "1"}, 403)
	for _, current := range []*fixture{a, child} {
		current.call(t, "users?all=true", nil, 403)
		current.call(t, "roles?all=true", nil, 403)
		current.call(t, "positions?all=true", nil, 403)
	}
	onlyDirectoryRows(t, a, "org-units", 3)
	brand := onlyDirectoryRows(t, child, "org-units", 1)[0].(object)
	if brand["name"] != "品牌甲" || brand["code"] != "A" || (brand["parentId"] != nil && brand["parentId"] != float64(0)) {
		t.Fatal("子账套未限定在核准品牌或返回了上级组织")
	}
	child.call(t, "org-units?all=true&orgUnitId=1", nil, 404)
	checkNoBusinessScope(t, child)
}

// checkRecipientGrant 只有受任成员持有新增账套的唯一管理分配与范围，审计保留实际操作者。
func checkRecipientGrant(t *testing.T, f *fixture, member uint32, book string) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), f.db.Client
	grant := db.HcmAssignment.Query().Where(hcmassignment.MembershipID(int64(member))).OnlyX(ctx)
	scope := db.HcmMemberScope.Query().Where(hcmmemberscope.AssignmentID(grant.ID)).OnlyX(ctx)
	if fmt.Sprint(grant.BookID) != book || grant.AssignedBy != 1 || scope.BookID != grant.BookID || scope.ScopeKind != "BOOK" || scope.ScopeKey != book {
		t.Fatal("受任成员授权、管理范围或分配人不符")
	}
	if db.HcmAssignment.Query().Where(hcmassignment.BookID(grant.BookID)).CountX(ctx) != 1 {
		t.Fatal("开账时增加了额外的管理员分配")
	}
	admin := db.Tenant.GetX(ctx, 1).AdminUserID
	event := db.HcmEvent.Query().Where(hcmevent.EventCode("BOOK_OPENED")).OnlyX(ctx)
	if admin == nil || *admin != 1 || event.ActorKey != "1/1/1" || event.BookID == nil || *event.BookID != grant.BookID {
		t.Fatal("企业原管理员被替换或开账审计未记录真实操作者及目标账套")
	}
}
