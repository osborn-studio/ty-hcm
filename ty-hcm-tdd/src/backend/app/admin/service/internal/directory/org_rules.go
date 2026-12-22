// 组织与岗位的业务校验。调用方已在外层事务锁定当前租户版本。
package directory

import (
	"context"
	"net/mail"
	"strings"
	"unicode"
	"unicode/utf8"

	// Holo 目录的数据模型与契约。
	api "go-wind-admin/api/gen/go/identity/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiporgunit"
	"go-wind-admin/app/admin/service/internal/data/ent/orgunit"
	"go-wind-admin/app/admin/service/internal/data/ent/position"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/orgactivation"
	"google.golang.org/protobuf/proto"
)

// orgMergeFields 仅应用协议白名单内的标量，显式零、空值和未提交分别处理。
func orgMergeFields(kind string, op *Operation, row *api.DirectoryItem) error {
	src, dst := op.Data.ProtoReflect(), row.ProtoReflect()
	fields := src.Descriptor().Fields()
	for _, key := range strings.Fields(editableFields[kind]) {
		if !op.Has(key) {
			continue
		}
		field := fields.ByJSONName(key)
		if field == nil || field.IsList() {
			return ErrInvalid
		}
		dst.Set(field, src.Get(field))
	}
	// 名称与编码统一使用去除首尾空格后的非空值。
	row.Name, row.Code = strings.TrimSpace(row.Name), strings.TrimSpace(row.Code)
	if row.Name == "" || row.Code == "" || strings.IndexFunc(row.Name+row.Code, unicode.IsControl) >= 0 {
		return ErrInvalid
	}
	return orgTextRules(row)
}

// orgTextRules 对目录文本、联系方式与状态做输入校验。
func orgTextRules(row *api.DirectoryItem) error {
	values := []string{row.Code, row.Name, row.RegistrationNumber, row.TaxId, row.Phone, row.Email, row.Address, row.Description}
	for _, v := range values {
		if !utf8.ValidString(v) || strings.ContainsRune(v, 0) || utf8.RuneCountInString(v) > 255 {
			return ErrInvalid
		}
	}
	// 客户端若填写电子邮箱则拒绝带显示名称的地址。
	if row.Email != "" {
		address, err := mail.ParseAddress(row.Email)
		if err != nil || address.Address != row.Email {
			return ErrInvalid
		}
	}
	if row.Status != "ON" && row.Status != "OFF" {
		return ErrInvalid
	}
	return nil
}

// prepare 在副本上打补丁，原始树用于检查上级与引用关系。
func (tr *orgTree) prepare(op *Operation) (*api.DirectoryItem, error) {
	row := &api.DirectoryItem{}
	if op.ID != 0 {
		n := tr.nodes[op.ID]
		if n == nil {
			return nil, ErrNotFound
		}
		row = proto.CloneOf(n.DirectoryItem)
	}
	if err := orgMergeFields("org", op, row); err != nil {
		return nil, err
	}
	// 采用当前 Holo Ent 实际支持的组织类别。
	if orgunit.TypeValidator(orgunit.Type(row.Type)) != nil {
		return nil, ErrInvalid
	}
	return row, tr.validateParent(row)
}

// validateParent 在同租户内阻止挂到自身或子孙，以及在停用上级下启用。
func (tr *orgTree) validateParent(row *api.DirectoryItem) error {
	parent := row.ParentId
	for parent != 0 {
		if row.Id == parent {
			return ErrInvalid
		}
		n := tr.nodes[parent]
		if n == nil {
			return ErrNotFound
		}
		// 停用节点在原位保留历史，但不能接收任何新的下级。
		if n.Status != "ON" && (row.Status == "ON" || row.Id == 0 || tr.nodes[row.Id].ParentId != row.ParentId) {
			return ErrInvalid
		}
		parent = n.ParentId
	}
	return tr.validateUnique(row)
}

// validateUnique 为父节点为空的顶层组织补充同级名称检查。
func (tr *orgTree) validateUnique(row *api.DirectoryItem) error {
	for _, n := range tr.nodes {
		if n.Id == row.Id {
			continue
		}
		if n.Code == row.Code || n.ParentId == row.ParentId && n.Name == row.Name {
			return ErrConflict
		}
	}
	return nil
}

// orgLeader 不允许指定其他企业或已失效的账号作为负责人。
func orgLeader(ctx context.Context, tx *ent.Tx, op *Operation, row *api.DirectoryItem) error {
	if !op.Has("leaderId") || op.ID == 0 && row.LeaderId == 0 {
		return nil
	}
	// 明确指定或清空负责人需要当前用户目录的查看资格。
	if !Allowed(op.Codes, "user", false) {
		return ErrForbidden
	}
	if row.LeaderId == 0 {
		return nil
	}
	ok, err := tx.User.Query().Where(user.ID(row.LeaderId), user.TenantID(op.TenantID),
		user.DeletedAtIsNil(), user.StatusEQ(user.StatusNormal)).Exist(ctx)
	if err == nil && !ok {
		return ErrNotFound
	}
	return err
}

// orgDisableCheck 检查有效下级、岗位与成员，不级联删除。
func orgDisableCheck(ctx context.Context, tx *ent.Tx, op *Operation, tr *orgTree) error {
	if op.ID == 0 || !op.Has("status") || op.Data.Status != "OFF" {
		return nil
	}
	// 核准办理的子树关系由时间线统一验证，岗位和成员按有效时刻核对。
	if op.BookID > 0 && !op.At.IsZero() {
		q := orgactivation.Query{TenantID: op.TenantID, At: op.At}
		return orgProjectionError(orgactivation.CanDisable(ctx, tx.Client(), q, op.ID))
	}
	for _, n := range tr.nodes[op.ID].children {
		if n.Status == "ON" {
			return ErrInUse
		}
	}
	// 按引用类型批量判断，不逐个组织或用户发起查询。
	used, err := tx.Position.Query().Where(position.TenantID(op.TenantID), position.OrgUnitID(op.ID),
		position.DeletedAtIsNil(), position.StatusEQ(position.StatusOn)).Exist(ctx)
	if err = orgInUse(used, err); err != nil {
		return err
	}
	return orgMemberCheck(ctx, tx, op)
}

// orgMemberCheck 同时识别 Holo 独立关联表和已有单归属字段。
func orgMemberCheck(ctx context.Context, tx *ent.Tx, op *Operation) error {
	used, err := tx.MembershipOrgUnit.Query().Where(membershiporgunit.TenantID(op.TenantID),
		membershiporgunit.OrgUnitID(op.ID), membershiporgunit.DeletedAtIsNil(),
		membershiporgunit.StatusEQ(membershiporgunit.StatusActive)).Exist(ctx)
	if err = orgInUse(used, err); err != nil {
		return err
	}
	// 保留平台单归属兼容校验。
	used, err = tx.Membership.Query().Where(membership.TenantID(op.TenantID), membership.OrgUnitID(op.ID),
		membership.DeletedAtIsNil(), membership.StatusEQ(membership.StatusActive)).Exist(ctx)
	return orgInUse(used, err)
}

// orgInUse 查询异常原样上抛，有引用时返回统一业务拒绝。
func orgInUse(used bool, err error) error {
	if err != nil {
		return err
	}
	if used {
		return ErrInUse
	}
	return nil
}
