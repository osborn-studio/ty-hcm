// 同一用户办理只接受一个业务目标、一个原因和一组版本。
package directory

import (
	"crypto/sha256"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	identity "go-wind-admin/api/gen/go/identity/service/v1"
	"google.golang.org/protobuf/proto"
	"slices"
	"strings"
	"unicode/utf8"
)

// validateEditor 仅身份、业务范围或管理资格变更走组合确认。普通资料继续按目录直接保存。
func validateEditor(in *api.UserEdit) error {
	if in == nil || in.Directory == nil || in.Directory.Data == nil || in.GuardVersion < 1 {
		return ErrInvalid
	}
	d := in.Directory
	if err := editorProfile(d); err != nil {
		return err
	}
	if d.Id == 0 && in.AccountVersion != 0 || d.Id != 0 && in.AccountVersion < 1 {
		return ErrInvalid
	}
	if in.Reason == "" || strings.TrimSpace(in.Reason) != in.Reason || strings.ContainsRune(in.Reason, 0) || utf8.RuneCountInString(in.Reason) > 500 {
		return ErrInvalid
	}
	return editorIntents(in)
}

// editorIntents 身份收回后仅能显式给新使用人重新分配。
func editorIntents(in *api.UserEdit) error {
	d := in.Directory
	if (slices.Contains(d.UpdateMask, "roleIds") || len(d.Data.RoleIds) > 0) && !slices.Contains([]string{"", "BIND", "REBIND"}, in.IdentityAction) {
		return ErrInvalid
	}
	if in.IdentityAction == "" && (in.PersonKey != "" || len(in.Allocations) == 0 && in.Administrator == nil) {
		return ErrInvalid
	}
	if d.Id == 0 && in.IdentityAction != "BIND" {
		return ErrInvalid
	}
	if in.Administrator != nil && (in.IdentityAction != "" || d.Id == 0) {
		return ErrInvalid
	}
	if len(in.Allocations) > 0 && !slices.Contains([]string{"", "BIND", "REBIND"}, in.IdentityAction) {
		return ErrInvalid
	}
	return nil
}

// editorProfile 资料未变时仍需原版本，不接受伪装成空变更的目录操作。
func editorProfile(d *identity.DirectoryChange) error {
	if d.Id > 0 && len(d.UpdateMask) == 0 {
		if !validKey(d.RequestKey) || d.ExpectedVersion == "" || !proto.Equal(d.Data, &identity.DirectoryItem{}) {
			return ErrInvalid
		}
		return nil
	}
	if slices.Contains(d.UpdateMask, "status") || d.Id > 0 && len(d.Data.RoleIds) > 0 && !slices.Contains(d.UpdateMask, "roleIds") {
		return ErrInvalid
	}
	return validateChange("user", d)
}

// nestedFields 拒绝在资料或授权子项夹带其他目标或变更依据。
func nestedFields(in *api.UserEdit, user uint32, key string, guard int64) bool {
	return (user == 0 || user == in.Directory.Id) && (key == "" || key == in.Directory.RequestKey) && (guard == 0 || guard == in.GuardVersion)
}

// normalizeEditor 把业务范围和管理事项同外层申请绑定。
func normalizeEditor(in *api.UserEdit) error {
	d := in.Directory
	if a := in.Administrator; a != nil {
		if !nestedFields(in, a.UserId, a.RequestKey, a.GuardVersion) || a.Reason != "" && a.Reason != in.Reason {
			return ErrInvalid
		}
		a.UserId, a.RequestKey, a.GuardVersion, a.Reason = d.Id, d.RequestKey, in.GuardVersion, in.Reason
	}
	seen := map[uint32]bool{}
	for _, v := range in.Allocations {
		if v == nil || v.RoleId == 0 || slices.Contains(d.Data.RoleIds, v.RoleId) || seen[v.RoleId] || !nestedFields(in, v.UserId, v.RequestKey, v.GuardVersion) || v.Reason != "" && v.Reason != in.Reason {
			return ErrInvalid
		}
		seen[v.RoleId] = true
		v.UserId, v.RequestKey, v.GuardVersion, v.Reason = d.Id, d.RequestKey, in.GuardVersion, in.Reason
	}
	return nil
}

// editorHash 整单幂等键覆盖账号代次、成员、账套和完整原始意图。仅持久化摘要。
func (u UserEditor) editorHash(in *api.UserEdit) (string, error) {
	raw, err := proto.MarshalOptions{Deterministic: true}.Marshal(in)
	if err != nil {
		return "", ErrInvalid
	}
	a := u.Actor
	value := fmt.Sprintf("user-editor/%d/%d/%d/%d/%d/%x", a.TenantID, a.UserID, a.MembershipID, a.Epoch, a.BookID, sha256.Sum256(raw))
	return fmt.Sprintf("%x", sha256.Sum256([]byte(value))), nil
}
