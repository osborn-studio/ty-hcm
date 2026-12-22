// 统一用户与角色成员编辑，不因页面入口不同而改变访问边界。
package directory

import (
	"testing"

	api "go-wind-admin/api/gen/go/identity/service/v1"
)

// TestHoloMembersDualAuth 用户和角色查看维护都有效，才能修改角色集合。
func TestHoloMembersDualAuth(t *testing.T) {
	s, op := directoryUserSample(t)
	op.Workspace = true
	op.Admin = false
	op.Codes = []string{"directory:user:read", "directory:user:write", "directory:role:read", "directory:org:read", "directory:org:write", "directory:position:read"}
	s.save(t, saveUser, op, ErrForbidden)
	// 同一开户请求补齐授权后才可办理。
	op.Codes = append(op.Codes, "directory:role:write")
	id := s.save(t, saveUser, op, nil)
	clear := &Operation{ID: id, Workspace: true, Mask: []string{"roleIds"}, Data: &api.DirectoryItem{}, Codes: op.Codes[:6]}
	s.save(t, saveUser, clear, ErrForbidden)
	clear.Codes = op.Codes[2:]
	s.save(t, saveUser, clear, ErrForbidden)
	clear.Codes = op.Codes
	s.save(t, saveUser, clear, nil)
}

// TestHoloMembersAccountState 整合实例中启停统一由原账号受理流程办理。
func TestHoloMembersAccountState(t *testing.T) {
	s, op := directoryUserSample(t)
	op.Workspace = true
	op.Codes = []string{"directory:user:read", "directory:user:write", "directory:role:read", "directory:role:write"}
	op.Data.Status = "DISABLED"
	s.save(t, saveUser, op, ErrForbidden)
	op.Data.Status = "NORMAL"
	id := s.save(t, saveUser, op, nil)
	// 改状态须走账号操作，提交原状态不构成启停。
	change := &Operation{ID: id, Workspace: true, Admin: true, Mask: []string{"status"}, Data: &api.DirectoryItem{Status: "DISABLED"}}
	s.save(t, saveUser, change, ErrForbidden)
	change.Data.Status = "NORMAL"
	s.save(t, saveUser, change, nil)
}
