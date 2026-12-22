// 确认企业四个预设在 Holo 角色与扩展中一一对应，发现差异时不自动覆盖。
package roles

import (
	"context"
	"fmt"
	"strings"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmroleprofile"
	"go-wind-admin/app/admin/service/internal/data/ent/role"
)

// ErrPresets 可由服务层独立提示核对预设，兼容既有冲突错误处理。
var ErrPresets = fmt.Errorf("企业预设角色缺失或名称、编码冲突：%w", ErrConflict)

// VerifyPresets 在调用方已有的企业控制行锁内验证稳定编码、规范名称、保护标记及状态。
func VerifyPresets(ctx context.Context, tx *ent.Tx, tid uint32) error {
	// 同时核对未接入业务扩展的历史平台角色，避免同名或重码冒用预设身份。
	rows, err := tx.Role.Query().Where(role.TenantID(tid), role.DeletedAtIsNil()).
		Select(role.FieldID, role.FieldCode, role.FieldName, role.FieldStatus, role.FieldIsProtected, role.FieldType).All(ctx)
	if err != nil {
		return err
	}
	profiles, err := tx.HcmRoleProfile.Query().Where(hcmroleprofile.TenantID(int64(tid)), hcmroleprofile.Kind("PRESET")).All(ctx)
	if err != nil {
		return err
	}
	if len(profiles) != len(presets) {
		return ErrPresets
	}
	return checkPresetRows(rows, profiles)
}

// checkPresetRows 预设编码和名称须对应同一条启用中的平台角色。
func checkPresetRows(rows []*ent.Role, profiles []*ent.HcmRoleProfile) error {
	active := make(map[int64]string, len(profiles))
	for _, p := range profiles {
		if p.State == "ENABLED" && p.ArchivedAt == nil {
			active[p.ID] = p.NameKey
		}
	}
	// 每个预设均应只匹配一个来源，不接管名称或编码相似的历史记录。
	for _, p := range presets {
		if !matchPreset(rows, active, p) {
			return ErrPresets
		}
	}
	return nil
}

// matchPreset 名称按企业判重规则比较，身份本身要求精确匹配。
func matchPreset(rows []*ent.Role, active map[int64]string, p Row) bool {
	key, found := nameKey(p.Name), false
	for _, r := range rows {
		// 跳过无关自定义角色。
		if (r.Code == nil || !strings.EqualFold(*r.Code, p.Code)) && (r.Name == nil || nameKey(*r.Name) != key) {
			continue
		}
		if found || !isPreset(r, p) || active[int64(r.ID)] != key {
			return false
		}
		found = true
	}
	return found
}

// isPreset 不通过名称推断管理身份，也不允许系统角色代替企业预设。
func isPreset(r *ent.Role, p Row) bool {
	return r.Code != nil && *r.Code == p.Code && r.Name != nil && *r.Name == p.Name &&
		r.IsProtected != nil && *r.IsProtected && r.Type != nil && *r.Type == role.TypeTenant &&
		r.Status != nil && *r.Status == role.StatusOn && r.DeletedAt == nil
}
