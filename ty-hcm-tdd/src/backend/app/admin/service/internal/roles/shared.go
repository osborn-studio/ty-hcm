// 企业角色是跨账套共用配置，必须在企业控制行锁内重新核验管理资格。
package roles

import (
	"context"
	"strings"
	"time"

	"go-wind-admin/app/admin/service/internal/adminscope"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmbook"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmbookorg"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmprovision"
	"go-wind-admin/app/admin/service/internal/data/ent/orgunit"
	"go-wind-admin/app/admin/service/internal/data/ent/role"
)

// verifyShared 只允许已开通初始账套覆盖整棵组织树且全部启用账套均获管理资格。
func (a Actor) verifyShared(ctx context.Context, db *ent.Client, books []adminscope.Book, now time.Time) error {
	if !a.SelectionEnabled {
		return ErrForbidden
	}
	p, err := db.HcmProvision.Query().Where(hcmprovision.TenantID(int64(a.TenantID)), hcmprovision.State("ACTIVE"),
		hcmprovision.InitialBookID(a.BookID)).Only(ctx)
	// 没有核准初始账套或开通资料缺失时不能沿用旧入口权限。
	if ent.IsNotFound(err) || ent.IsNotSingular(err) {
		return ErrForbidden
	}
	if err != nil {
		return err
	}
	if err = a.verifyRoot(ctx, db, p.RootOrgID, now); err != nil {
		return err
	}
	return a.coverBooks(ctx, db, books)
}

// verifyRoot 核准集团根和单体企业根均须启用，包含下级的 HR 映射必须在有效期内。
func (a Actor) verifyRoot(ctx context.Context, db *ent.Client, root int64, now time.Time) error {
	err := requireActive(db.OrgUnit.Query().Where(orgunit.TenantID(a.TenantID), orgunit.ID(uint32(root)),
		orgunit.StatusEQ(orgunit.StatusOn), orgunit.DeletedAtIsNil(), orgunit.Or(orgunit.ParentIDIsNil(), orgunit.ParentID(0))).Exist(ctx))
	if err != nil {
		return err
	}
	// 映射不能来自其他业务、分支或已失效的管理范围。
	return requireActive(db.HcmBookOrg.Query().Where(hcmbookorg.TenantID(int64(a.TenantID)), hcmbookorg.BookID(a.BookID),
		hcmbookorg.OrgID(root), hcmbookorg.Business("HR"), hcmbookorg.PurposeIn("SUMMARY", "PRIMARY"), hcmbookorg.IncludeChildren(true),
		hcmbookorg.ValidFromLTE(now), hcmbookorg.Or(hcmbookorg.ValidUntilIsNil(), hcmbookorg.ValidUntilGT(now))).Exist(ctx))
}

// coverBooks 管理权限由刚刚核准的 adminscope.Active 提供，不能用普通业务候选代替。
func (a Actor) coverBooks(ctx context.Context, db *ent.Client, books []adminscope.Book) error {
	ids := make([]int64, 0, len(books))
	for _, b := range books {
		ids = append(ids, b.ID)
	}
	// 检索本企业是否仍有未取得管理资格的账套。
	missing, err := db.HcmBook.Query().Where(hcmbook.TenantID(int64(a.TenantID)), hcmbook.Status("ENABLED"), hcmbook.IDNotIn(ids...)).Exist(ctx)
	return requireActive(!missing, err)
}

// validateEntry 仅新入口创建时可指定编码，禁止通过启停和编辑动作换码。
func (a Actor) validateEntry(c Change) error {
	if !a.RequireShared && c.Action == "DELETE" {
		return ErrInvalid
	}
	if !a.RequireShared || c.Action != "CREATE" {
		if c.Code != "" {
			return ErrInvalid
		}
		return nil
	}
	// 与通用目录沿用相同编码格式和保留命名空间。
	if !validKey(c.Code) {
		return ErrInvalid
	}
	code := strings.ToLower(c.Code)
	if strings.HasPrefix(code, "platform:") || strings.HasPrefix(code, "hcm:") {
		return ErrForbidden
	}
	return nil
}

// checkCode 包含已停用及已删除的稳定编码，不能用新身份复用旧角色的编码。
func (op *operation) checkCode(ctx context.Context, tx *ent.Tx) error {
	if op.input.Code == "" {
		return nil
	}
	// 仅在当前企业内判重，覆盖没有业务扩展的历史 Holo 角色。
	used, err := tx.Role.Query().Where(role.TenantID(op.actor.TenantID), role.CodeEqualFold(op.input.Code)).Exist(ctx)
	if err != nil {
		return err
	}
	if used {
		return ErrConflict
	}
	return nil
}
