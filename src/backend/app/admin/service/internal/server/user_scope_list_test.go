// 用户目录只给获准门店里的人和本人：列表、筛选、候选、总数、角色成员和维护用同一个范围，联系方式只给系统管理员和本人。
package server_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/pkg/entgo/viewer"
)

// userCodes 用户页要用到的全部目录权限。
var userCodes = []string{"directory:org:read", "directory:position:read", "directory:user:read", "directory:user:write", "directory:role:read"}

// userScopeCase 在一店店员之外，另有一店、二店、两店兼任和没有组织的四个人。
type userScopeCase struct {
	*scopeCase                // 管理员和店员的会话
	people     map[string]any // 登录名到账号编号
}

// newUserScopeCase 每个人都有虚构的手机和邮箱，店员本人也有。
func newUserScopeCase(t *testing.T, items []string, codes ...string) *userScopeCase {
	t.Helper()
	x := &userScopeCase{scopeCase: newScopeCase(t, items, codes...), people: map[string]any{}}
	shops := map[string][]uint32{"first_a": {4001}, "second_b": {4002}, "both_c": {4001, 4002}, "none_d": nil}
	// 固定先后，列表按编号排列才好核对。
	for n, name := range []string{"first_a", "second_b", "both_c", "none_d"} {
		x.people[name] = x.hire(t, name, n, shops[name])
	}
	own := memberEntry(t, x.fixture, "users", x.id)
	own["phone"], own["email"] = "13800000009", "self@example.test"
	in := dirUpdate(own, "phone", own["phone"])
	in["data"].(object)["email"], in["updateMask"] = own["email"], []string{"phone", "email"}
	x.putDirectory(t, fmt.Sprint("users/", x.id), in, 200)
	return x
}

// hire 由管理员开户并写明组织，联系方式按序号区分。
func (x *userScopeCase) hire(t *testing.T, name string, n int, orgs []uint32) any {
	t.Helper()
	data := object{"username": name, "realname": "合成" + name, "password": newAccountInput(t, x.fixture)["password"],
		"phone": fmt.Sprint("1390000000", n), "email": name + "@example.test", "orgUnitIds": orgs}
	return x.call(t, "users", orgRequest(data), 200)["id"]
}

// entry 店员看到的某个人，没有就是空值。
func (x *userScopeCase) entry(t *testing.T, name string) object {
	t.Helper()
	for _, raw := range x.staff.call(t, "users?all=true", nil, 200)["items"].([]any) {
		if row := raw.(object); row["username"] == name {
			return row
		}
	}
	return nil
}

// TestUserScopeList 列表、分页、选人候选、搜索和门店筛选都只有一店的人和本人，总数也不算别人。
func TestUserScopeList(t *testing.T) {
	x := newUserScopeCase(t, []string{"org.read"}, userCodes...)
	for _, path := range []string{"users?all=true", "users?page=1&pageSize=20", "users?status=NORMAL&all=true"} {
		require.Equal(t, []any{"tested_m1", "first_a", "both_c"}, x.columns(t, path, "username"), path)
	}
	// 搜索和门店筛选在同一个范围里进行。
	require.Equal(t, []any{"first_a"}, x.columns(t, "users?keyword=first", "username"))
	require.Equal(t, []any{"first_a", "both_c"}, x.columns(t, "users?orgUnitId=4001&all=true", "username"))
	for _, word := range []string{"second_b", "none_d"} {
		require.Empty(t, x.columns(t, "users?all=true&keyword="+word, "id"), word)
	}
	// 看不到的门店和不存在的门店答复相同。
	for _, id := range []int{4002, 2, 1, 99999} {
		x.staff.call(t, fmt.Sprint("users?all=true&orgUnitId=", id), nil, 404)
	}
	require.Len(t, x.call(t, "users?all=true", nil, 200)["items"], 6)
}

// TestUserScopeContact 手机和邮箱只给本人和系统管理员，别人的整项不出现，也不能靠搜索试出来。
func TestUserScopeContact(t *testing.T) {
	x := newUserScopeCase(t, []string{"org.read"}, userCodes...)
	own := x.entry(t, "tested_m1")
	require.Equal(t, []any{"13800000009", "self@example.test"}, []any{own["phone"], own["email"]})
	for _, name := range []string{"first_a", "both_c"} {
		row := x.entry(t, name)
		require.NotContains(t, row, "phone", name)
		require.NotContains(t, row, "email", name)
	}
	got := x.staff.call(t, "users?all=true", nil, 200)
	require.Contains(t, got, "rootCount")
	raw, err := json.Marshal(got)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "1390000000")
	// 完整号码、号码片段和邮箱都搜不出人。
	for _, word := range []string{"13900000000", "139", "first_a@example.test", "example.test"} {
		require.Empty(t, x.columns(t, "users?all=true&keyword="+word, "id"), word)
	}
	admin := memberEntry(t, x.fixture, "users", x.people["second_b"])
	require.Equal(t, []any{"13900000001", "second_b@example.test"}, []any{admin["phone"], admin["email"]})
	require.Len(t, x.call(t, "users?all=true&keyword=13900000001", nil, 200)["items"], 1)
}

// TestUserScopeMembers 角色成员只列看得到的人，和用户列表一致。
func TestUserScopeMembers(t *testing.T) {
	x := newUserScopeCase(t, []string{"org.read"}, userCodes...)
	role := uxRole(t, x.fixture, "成员核对", "member-scope")
	for _, name := range []string{"first_a", "second_b"} {
		row := memberEntry(t, x.fixture, "users", x.people[name])
		x.putDirectory(t, fmt.Sprint("users/", row["id"]), dirUpdate(row, "roleIds", []any{role}), 200)
	}
	require.Equal(t, []any{x.people["first_a"]}, memberEntry(t, x.staff, "roles", role)["memberIds"])
	require.Len(t, memberEntry(t, x.fixture, "roles", role)["memberIds"], 2)
}

// uxRole 新建并启用一个自建角色，返回编号。
func uxRole(t *testing.T, f *fixture, name, code string) any {
	t.Helper()
	made := bookRoleAction(t, f, object{"action": "CREATE", "name": name, "code": code, "description": name})
	bookRoleAction(t, f, object{"action": "ENABLE", "id": made["id"], "expectedVersion": made["version"]})
	return made["id"]
}

// TestUserScopeRevoked 没有组织查看授权时只剩本人，授予和撤销在同一个登录会话里马上生效。
func TestUserScopeRevoked(t *testing.T) {
	x := newUserScopeCase(t, []string{"shift.view"}, userCodes...)
	require.Equal(t, []any{"tested_m1"}, x.columns(t, "users?all=true", "username"))
	r := x.grant(t, "org.read")
	require.Len(t, x.columns(t, "users?all=true", "username"), 3)
	q := directRequest(t, x.fixture, x.id, "REVOKE")
	q["recordId"], q["recordVersion"] = r["id"], r["version"]
	directCommit(t, x.fixture, q)
	require.Equal(t, []any{"tested_m1"}, x.columns(t, "users?all=true", "username"))
}

// TestUserScopeUnregistered 还没有登记组织版本的企业用同一个范围，不退回完整目录。
func TestUserScopeUnregistered(t *testing.T) {
	x := newUserScopeCase(t, []string{"org.read"}, userCodes...)
	x.db.Client.HcmOrgVersion.Delete().ExecX(viewer.NewSystemViewerContext(t.Context()))
	require.Equal(t, []any{"tested_m1", "first_a", "both_c"}, x.columns(t, "users?all=true", "username"))
}

// TestUserScopeWrite 只能维护看得到的人，二店的人按不存在处理，版本写对写错答复相同。
func TestUserScopeWrite(t *testing.T) {
	x := newUserScopeCase(t, []string{"org.read"}, userCodes...)
	for _, name := range []string{"second_b", "none_d"} {
		row := memberEntry(t, x.fixture, "users", x.people[name])
		path := fmt.Sprint("users/", row["id"])
		x.staff.putDirectory(t, path, dirUpdate(row, "realname", "改名"), 404)
		x.staff.putDirectory(t, path, dirUpdate(object{"version": "999999"}, "realname", "改名"), 404)
		require.Equal(t, row, memberEntry(t, x.fixture, "users", row["id"]))
	}
	x.staff.putDirectory(t, "users/99999", dirUpdate(object{"version": "1"}, "realname", "改名"), 404)
	// 一店的人照常能改姓名，联系方式只能改自己的。
	row := x.entry(t, "first_a")
	path := fmt.Sprint("users/", row["id"])
	saved := x.staff.putDirectory(t, path, dirUpdate(row, "realname", "合成新名"), 200)
	for key, value := range map[string]string{"phone": "13700000000", "email": "new@example.test"} {
		x.staff.putDirectory(t, path, dirUpdate(saved, key, value), 403)
	}
	x.staff.putDirectory(t, fmt.Sprint("users/", x.id), dirUpdate(x.entry(t, "tested_m1"), "phone", "13700000001"), 200)
	require.Equal(t, "13900000000", memberEntry(t, x.fixture, "users", row["id"])["phone"])
}

// TestUserScopeLinks 归属只能在获准门店里增减，看不到的原归属保持不变。
func TestUserScopeLinks(t *testing.T) {
	x := newUserScopeCase(t, []string{"org.read"}, userCodes...)
	row := x.entry(t, "both_c")
	path := fmt.Sprint("users/", row["id"])
	// 不能挪去二店，也不能把二店的归属去掉。
	first := x.entry(t, "first_a")
	x.staff.putDirectory(t, fmt.Sprint("users/", first["id"]), dirUpdate(first, "orgUnitIds", []int{4001, 4002}), 403)
	x.staff.putDirectory(t, path, dirUpdate(row, "orgUnitIds", []int{4001}), 403)
	x.staff.putDirectory(t, path, dirUpdate(row, "orgUnitIds", []int{}), 403)
	// 只去掉一店时，二店照旧保留，之后这个人就看不到了。
	x.staff.putDirectory(t, path, dirUpdate(row, "orgUnitIds", []int{4002}), 200)
	require.Equal(t, []any{4002.0}, memberEntry(t, x.fixture, "users", row["id"])["orgUnitIds"])
	require.Nil(t, x.entry(t, "both_c"))
}

// TestUserScopeCreate 新建时必须归到获准的门店，否则建完自己也看不到。
func TestUserScopeCreate(t *testing.T) {
	x := newUserScopeCase(t, []string{"org.read"}, userCodes...)
	data := object{"username": "fresh_e", "realname": "合成新人", "password": newAccountInput(t, x.fixture)["password"]}
	x.staff.call(t, "users", orgRequest(maps.Clone(data)), 400)
	for org, want := range map[int]int{4002: 403, 99999: 403} {
		in := maps.Clone(data)
		in["orgUnitIds"] = []int{org}
		x.staff.call(t, "users", orgRequest(in), want)
	}
	// 归到一店可以建，建完就在列表里。
	data["orgUnitIds"] = []int{4001}
	x.staff.call(t, "users", orgRequest(data), 200)
	require.NotNil(t, x.entry(t, "fresh_e"))
}
