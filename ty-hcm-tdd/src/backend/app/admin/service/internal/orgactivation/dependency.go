// 有效期变动到达时重查原 Holo 引用，不能将受理时刻的有效性延续到今天。
package orgactivation

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiporgunit"
	"go-wind-admin/app/admin/service/internal/data/ent/orgunit"
	"go-wind-admin/app/admin/service/internal/data/ent/position"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
)

// CanDisable 在目录事务内核实目标所属企业，引用按批准的生效时刻计算。
func CanDisable(ctx context.Context, db *ent.Client, q Query, id uint32) error {
	if ctx == nil || db == nil || q.TenantID == 0 || id == 0 || q.At.IsZero() {
		return ErrConflict
	}
	// 旧目录中只有同一企业真实存在的单位可被停用。
	found, err := db.OrgUnit.Query().Where(orgunit.ID(id), orgunit.TenantID(q.TenantID), orgunit.DeletedAtIsNil()).Exist(ctx)
	if err != nil {
		return err
	}
	if !found {
		return ErrConflict
	}
	d := dependencies{ctx: ctx, db: db, tenant: q.TenantID}
	return d.check(deadlines{q.At: {id}})
}

// dependencies 同一批停用的岗位及成员均按同一事务、企业核验。
type dependencies struct {
	ctx    context.Context // 目录事务上下文
	db     *ent.Client     // 事务客户端
	tenant uint32          // 企业
}

// recheckLinks 批量检查全部到期的负责人及停用目标。
func (b *batch) recheckLinks() error {
	disabled := deadlines{}
	leaders := map[uint32]bool{}
	// 延迟执行仍按每个组织的原生效时刻检查，不能补成当天统一时刻。
	for id, row := range b.latest {
		n := b.view[id]
		if n.Status == "OFF" {
			disabled[row.EffectiveAt] = append(disabled[row.EffectiveAt], id)
		}
		if n.LeaderID != 0 {
			leaders[n.LeaderID] = true
		}
	}
	// 首先核实当期负责人账号，停用和合并不得留下在用引用。
	if err := b.checkLeaders(leaders); err != nil || len(disabled) == 0 {
		return err
	}
	d := dependencies{ctx: b.ctx, db: b.tx.Client(), tenant: b.TenantID}
	return d.check(disabled)
}

// check 三类依赖各做一次批量核验，不逐节点读库。
func (d dependencies) check(stops deadlines) error {
	if len(stops) == 0 {
		return nil
	}
	if err := d.checkPositions(stops); err != nil {
		return err
	}
	return d.checkMembers(stops)
}

// checkLeaders 原目录按企业有效用户检查负责人，缺失或已停用都不能通过。
func (b *batch) checkLeaders(leaders map[uint32]bool) error {
	if len(leaders) == 0 {
		return nil
	}
	ids := make([]uint32, 0, len(leaders))
	for id := range leaders {
		ids = append(ids, id)
	}
	// 负责人身份由当前企业有效账号决定。
	count, err := b.tx.User.Query().Where(user.TenantID(b.TenantID), user.IDIn(ids...),
		user.DeletedAtIsNil(), user.StatusEQ(user.StatusNormal)).Count(b.ctx)
	if err != nil {
		return err
	}
	if count != len(ids) {
		return ErrConflict
	}
	return nil
}

// checkPositions 预约岗位也要保护，截止时刻已至的存量行不再阻止停用。
func (d dependencies) checkPositions(stops deadlines) error {
	exists, err := d.db.Position.Query().Where(position.TenantID(d.tenant),
		position.StatusEQ(position.StatusOn), position.DeletedAtIsNil(),
		overlaps(stops, position.OrgUnitIDIn, position.EndAtIsNil(), position.EndAtGT)).Exist(d.ctx)
	return referenced(exists, err)
}

// checkMembers 独立多组织关联与原成员单归属必须共同释放。
func (d dependencies) checkMembers(stops deadlines) error {
	exists, err := d.db.MembershipOrgUnit.Query().Where(membershiporgunit.TenantID(d.tenant),
		membershiporgunit.DeletedAtIsNil(), membershiporgunit.StatusIn(membershiporgunit.StatusActive, membershiporgunit.StatusPending),
		overlaps(stops, membershiporgunit.OrgUnitIDIn, membershiporgunit.EndAtIsNil(), membershiporgunit.EndAtGT)).Exist(d.ctx)
	if err = referenced(exists, err); err != nil {
		return err
	}
	// 兼容企业直接归属字段，包括待生效和受邀成员。
	exists, err = d.db.Membership.Query().Where(membership.TenantID(d.tenant),
		membership.DeletedAtIsNil(), membership.StatusIn(membership.StatusActive, membership.StatusPending, membership.StatusInvited),
		overlaps(stops, membership.OrgUnitIDIn, membership.EndAtIsNil(), membership.EndAtGT)).Exist(d.ctx)
	return referenced(exists, err)
}

// referenced 保留底层访问失败，不能把读取异常当作无引用。
func referenced(exists bool, err error) error {
	if err != nil {
		return err
	}
	if exists {
		return ErrInUse
	}
	return nil
}
