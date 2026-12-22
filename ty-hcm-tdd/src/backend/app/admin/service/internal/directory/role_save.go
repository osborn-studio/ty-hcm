// Holo RoleRepo 企业角色写入，保留平台现有身份保护并与权限点在同一事务维护。
package directory

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	api "go-wind-admin/api/gen/go/identity/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmroleprofile"
	"go-wind-admin/app/admin/service/internal/data/ent/role"
	"go-wind-admin/app/admin/service/internal/roles"
)

// saveRole 由外层授权及锁定版本后调用，任何错误均回滚角色、权限和身份状态。
func saveRole(ctx context.Context, tx *ent.Tx, op *Operation) (uint32, error) {
	// 选账模式不再通过目录维护角色身份，权限关系独立提交。
	if op.BookID > 0 {
		return saveBookPermissions(ctx, tx, op)
	}
	row, err := editRole(ctx, tx.Client(), op)
	if err != nil {
		return 0, err
	}
	if err := checkRole(ctx, tx.Client(), op, row); err != nil {
		return 0, err
	}
	// 同时维护登录所需的角色状态，且只修改显式提交的权限关系。
	id, err := persistRole(ctx, tx, op, row)
	if err != nil {
		return 0, err
	}
	if op.Has("permissionIds") {
		err = replacePermissions(ctx, tx, op, id)
	}
	return id, err
}

// saveBookPermissions 只更新本企业自定义角色的通用权限，保留原编码、生命周期和成员。
func saveBookPermissions(ctx context.Context, tx *ent.Tx, op *Operation) (uint32, error) {
	// 新增、混合字段或无权维护时须走企业入口。
	if op.ID == 0 || len(op.Mask) != 1 || !op.Has("permissionIds") || !op.Admin && !Allowed(op.Codes, "role", true) {
		return 0, ErrForbidden
	}
	// 沿用保护标记、原授权集合和平台权限目录校验，兼容历史自动编码。
	if _, err := editRole(ctx, tx.Client(), op); err != nil {
		return 0, err
	}
	if err := op.verifyBookPresets(ctx, tx); err != nil {
		return 0, err
	}
	return op.ID, op.replaceBookPermissions(ctx, tx)
}

// verifyBookPresets 共用角色的权限树和成员变更均要按企业控制行核验预设。
func (op *Operation) verifyBookPresets(ctx context.Context, tx *ent.Tx) error {
	if !op.Workspace || op.BookID == 0 {
		return nil
	}
	err := roles.VerifyPresets(ctx, tx, op.TenantID)
	if errors.Is(err, roles.ErrPresets) {
		return errors.Join(ErrConflict, err)
	}
	return err
}

// replaceBookPermissions 仅推进有效扩展的版本，草稿和停用状态不变。
func (op *Operation) replaceBookPermissions(ctx context.Context, tx *ent.Tx) error {
	n, err := tx.HcmRoleProfile.Update().Where(hcmroleprofile.TenantID(int64(op.TenantID)), hcmroleprofile.ID(int64(op.ID)),
		hcmroleprofile.Kind("CUSTOM"), hcmroleprofile.ArchivedAtIsNil(), hcmroleprofile.StateIn("DRAFT", "ENABLED", "DISABLED")).AddVersion(1).Save(ctx)
	if err != nil {
		return err
	}
	// 无有效扩展或归档后拒绝写入。
	if n != 1 {
		return ErrForbidden
	}
	return replacePermissions(ctx, tx, op, op.ID)
}

// editRole 仅可操作本企业通用角色，不可改写预设身份。
func editRole(ctx context.Context, db *ent.Client, op *Operation) (*api.DirectoryItem, error) {
	if op.ID == 0 {
		return op.Data, nil
	}
	r, err := tenantRoles(db, op.TenantID).Where(role.ID(op.ID)).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if orgValue(r.IsProtected) {
		return nil, ErrForbidden
	}
	// 修改前确认操作者有资格维护原权限集合。
	if err = checkDelegableRoles(ctx, db, op, []uint32{op.ID}); err != nil {
		return nil, err
	}
	return mergeRole(roleItem(r), op), nil
}

// mergeRole 沿用更新掩码，仅覆盖传入项。
func mergeRole(r *api.DirectoryItem, op *Operation) *api.DirectoryItem {
	if op.Has("name") {
		r.Name = op.Data.Name
	}
	if op.Has("code") {
		r.Code = op.Data.Code
	}
	// 状态、排序和备注都允许独立提交。
	if op.Has("description") {
		r.Description = op.Data.Description
	}
	if op.Has("sortOrder") {
		r.SortOrder = op.Data.SortOrder
	}
	if op.Has("status") {
		r.Status = op.Data.Status
	}
	return r
}

// roleKey 与登录角色扩展表保持同一名称判重方式。
func roleKey(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'A' && r <= 'Z' {
			return r + 'a' - 'A'
		}
		return r
	}, strings.Join(strings.Fields(s), ""))
}

// checkRole 校验目录字段，并保留平台及人事专属名称空间。
func checkRole(ctx context.Context, db *ent.Client, op *Operation, r *api.DirectoryItem) error {
	if !op.Admin && !Allowed(op.Codes, "role", true) {
		return ErrForbidden
	}
	if r.Status == "" && op.ID == 0 {
		r.Status = "ON"
	}
	if r.Status != "ON" && r.Status != "OFF" || r.Name == "" || strings.TrimSpace(r.Name) != r.Name {
		return ErrInvalid
	}
	if !validKey(r.Code) || utf8.RuneCountInString(r.Name) > 64 || len(r.Description) > 1023 {
		return ErrInvalid
	}
	// 角色命名空间不能冒充预设角色。
	code := strings.ToLower(r.Code)
	if strings.HasPrefix(code, "platform:") || strings.HasPrefix(code, "hcm:") {
		return ErrForbidden
	}
	return uniqueRole(ctx, db, op, r)
}

// uniqueRole 同企业的名称和稳定编码不能重名。
func uniqueRole(ctx context.Context, db *ent.Client, op *Operation, r *api.DirectoryItem) error {
	taken, err := tenantRoles(db, op.TenantID).Where(role.IDNEQ(op.ID), role.Or(role.CodeEQ(r.Code), role.NameEQ(r.Name))).Exist(ctx)
	if err != nil {
		return err
	}
	if taken {
		return ErrConflict
	}
	// 历史角色的规范化名称也须检查。
	dup, err := db.HcmRoleProfile.Query().Where(hcmroleprofile.TenantID(int64(op.TenantID)),
		hcmroleprofile.IDNEQ(int64(op.ID)), hcmroleprofile.NameKey(roleKey(r.Name))).Exist(ctx)
	if err != nil {
		return err
	}
	if dup {
		return ErrConflict
	}
	return nil
}

// persistRole 复用 Holo 企业角色字段及状态、操作员记录。
func persistRole(ctx context.Context, tx *ent.Tx, op *Operation, r *api.DirectoryItem) (uint32, error) {
	if op.ID == 0 {
		item, err := tx.Role.Create().SetTenantID(op.TenantID).SetName(r.Name).SetCode(r.Code).
			SetType(role.TypeTenant).SetIsProtected(false).SetDescription(r.Description).SetSortOrder(r.SortOrder).
			SetStatus(role.Status(r.Status)).SetCreatedBy(op.ActorID).Save(ctx)
		if err != nil {
			return 0, err
		}
		return item.ID, writeRoleState(ctx, tx, item, true)
	}
	// 原记录已按租户、受保护状态和版本检查。
	item, err := tx.Role.UpdateOneID(op.ID).SetName(r.Name).SetCode(r.Code).SetDescription(r.Description).
		SetSortOrder(r.SortOrder).SetStatus(role.Status(r.Status)).SetUpdatedBy(op.ActorID).Save(ctx)
	if err != nil {
		return 0, err
	}
	return item.ID, writeRoleState(ctx, tx, item, false)
}

// writeRoleState 对齐既有登录服务的角色扩展；不建立 HR 业务分配。
func writeRoleState(ctx context.Context, tx *ent.Tx, r *ent.Role, create bool) error {
	state := "DISABLED"
	if orgValue(r.Status) == role.StatusOn {
		state = "ENABLED"
	}
	id, tenant, key := int64(r.ID), int64(*r.TenantID), roleKey(*r.Name)
	if create {
		return tx.HcmRoleProfile.Create().SetID(id).SetTenantID(tenant).SetNameKey(key).SetKind("CUSTOM").SetState(state).Exec(ctx)
	}
	// 归档和预设身份不得通过通用目录重新启用。
	n, err := tx.HcmRoleProfile.Update().Where(hcmroleprofile.ID(id), hcmroleprofile.TenantID(tenant),
		hcmroleprofile.Kind("CUSTOM"), hcmroleprofile.ArchivedAtIsNil()).SetState(state).SetNameKey(key).AddVersion(1).Save(ctx)
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrForbidden
	}
	return nil
}
