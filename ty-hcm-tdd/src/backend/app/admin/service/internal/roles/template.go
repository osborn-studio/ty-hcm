// 企业模板与角色定义复用同一个管理事务、引用统计和预览有效期。
package roles

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/role"
	"time"
)

// TemplateRow 取当前企业的稳定角色和扩展版本，缺失数据禁止补猜。
func (a Actor) TemplateRow(ctx context.Context, tx *ent.Tx, id uint32) (Row, error) {
	current, err := tx.Role.Query().Where(role.TenantID(a.TenantID), role.ID(id), role.DeletedAtIsNil()).Only(ctx)
	if err != nil {
		return Row{}, err
	}
	rows, err := attachProfiles(ctx, tx, a.TenantID, []*ent.Role{current})
	if err != nil {
		return Row{}, err
	}
	return rows[0], nil
}

// TemplateReferences 计算将受模板变更影响的当前与预约分配、任务及流程规则。
func (a Actor) TemplateReferences(ctx context.Context, tx *ent.Tx, id uint32, now time.Time) (Impact, error) {
	op := operation{actor: a, input: Change{ID: id}, now: now}
	err := op.references(ctx, tx)
	return op.impact, err
}

// ReviewTemplate 预览与确认绑定相同身份、登录选择代次、完整申请及影响摘要。
func (s *Store) ReviewTemplate(a Actor, digest string, write bool) error {
	return s.reviewShared(a, "ROLE_TEMPLATE", digest, write)
}

// reviewShared 各业务独立保存核准依据，禁止跨入口复用。
func (s *Store) reviewShared(a Actor, kind, digest string, write bool) error {
	if !a.RequireShared || a.Choice == nil || !a.Choice.Current(a.BookID) || digest == "" {
		return ErrForbidden
	}
	key := fingerprint([]any{kind, a.TenantID, a.UserID, a.MembershipID, a.Epoch, a.BookID, a.Choice.Revision(), digest})
	if key == "" {
		return ErrInvalid
	}
	return s.previewToken(key, write)
}

// ReviewOrg 单独绑定组织变更、经办会话、审批材料和影响。
func (s *Store) ReviewOrg(a Actor, digest string, write bool) error {
	return s.reviewShared(a, "ORG", digest, write)
}
