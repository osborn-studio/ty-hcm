// 幂等回执同样要求当前授权，不能凭同一请求号沿用先前管理权。
package server_test

import (
	"crypto/rand"
	"fmt"
	"testing"
)

// roleOperator 为独立管理人准备用户和角色的完整授权，并保留角色只读的降级集合。
func roleOperator(t *testing.T, f *fixture) (*fixture, object, []any) {
	t.Helper()
	role, _, login := directoryReader(t, f)
	var write any
	var read []any
	for _, item := range f.call(t, "permissions?all=true", nil, 200)["items"].([]any) {
		row := item.(object)
		switch row["code"] {
		case "directory:user:read", "directory:user:write", "directory:role:read":
			read = append(read, row["id"])
		case "directory:role:write":
			write = row["id"]
		}
	}
	// 留下同一组仅有角色查看权限的编号。
	return f.memberOperator(t, role, login, append(read, write)), role, read
}

// memberOperator 先为成员配置角色，再使用独立登录验证权限。
func (f *fixture) memberOperator(t *testing.T, role, login object, ids []any) *fixture {
	t.Helper()
	path := fmt.Sprintf("roles/%v", role["id"])
	updated := f.putDirectory(t, path, dirUpdate(role, "permissionIds", ids), 200)
	role["version"] = updated["version"]
	manager := *f
	manager.token = manager.call(t, "login", login, 200)["access_token"].(string)
	return &manager
}

// TestHoloMembersRetryAccess 操作人失去角色维护权后，旧请求重放与新请求都拒绝。
func TestHoloMembersRetryAccess(t *testing.T) {
	f := workspaceFixture(t)
	f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
	manager, authority, remaining := roleOperator(t, f)
	usr := newDirectoryMember(t, f)
	data := object{"name": "新成员角色", "code": "extra", "status": "ON"}
	role := f.call(t, "roles", object{"data": data, "requestKey": rand.Text()}, 200)
	path := fmt.Sprintf("users/%v", usr["id"])
	cmd := dirUpdate(usr, "roleIds", []any{role["id"]})
	saved := manager.putDirectory(t, path, cmd, 200)
	// 管理员保留该角色的查看权限，撤销其维护权限。
	action := fmt.Sprintf("roles/%v", authority["id"])
	f.putDirectory(t, action, dirUpdate(authority, "permissionIds", remaining), 200)
	manager.putDirectory(t, path, cmd, 403)
	manager.putDirectory(t, path, dirUpdate(saved, "roleIds", []any{}), 403)
	manager.putDirectory(t, path, dirUpdate(saved, "realname", "仍可改名"), 200)
}

// newDirectoryMember 复用随机凭据创建不带初始角色的操作目标。
func newDirectoryMember(t *testing.T, f *fixture) object {
	t.Helper()
	input := newAccountInput(t, f)
	data := object{"username": input["username"], "password": input["password"], "realname": "测试成员"}
	return f.call(t, "users", object{"data": data, "requestKey": rand.Text()}, 200)
}
