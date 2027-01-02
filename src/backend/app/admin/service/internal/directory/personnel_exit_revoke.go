// 清退与人事生效共用同一个数据库事务和受理依据。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmaccountepoch"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdelegation"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmmemberscope"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperaccesslink"
	gb "go-wind-admin/app/admin/service/internal/data/ent/hcmpergrantbasis"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
)

// clearAccess 独立依据仍有效的行只结束本次雇佣来源。
func (x *exitSources) clearAccess(log *changeBatch) error {
	if err := x.revokeAssignments(); err != nil {
		return err
	}
	if err := x.revokePersonal(); err != nil {
		return err
	}
	if err := x.invalidateMembers(); err != nil {
		return err
	}
	// 即使原件仍由其他工作支持，也必须单独结束离职工作的授权依据。
	if err := x.closeBasis(log); err != nil {
		return err
	}
	return x.endLinks(log)
}

// closeBasis 用本次工作来源的精确主键收紧依据，已预约结束的链接本身不再改写。
func (x *exitSources) closeBasis(log *changeBatch) error {
	ids := make([]int64, 0, len(x.links))
	for _, row := range x.links {
		ids = append(ids, row.ID)
	}
	rows, err := x.Tx.HcmPerGrantBasis.Query().Where(gb.TenantID(x.q.Tenant), gb.BookID(x.q.Book), gb.AccessLinkIDIn(ids...),
		gb.Or(gb.EndAtIsNil(), gb.EndAtGT(x.Now))).Order(ent.Asc(gb.FieldID)).ForUpdate().All(x.ctx)
	if err != nil || len(rows) == 0 {
		return err
	}
	// 只记录实际推进版本的依据，保留原预约截止早于停权的历史。
	ids = ids[:0]
	for _, row := range rows {
		log.closeRow("GRANT_BASIS", row.ID, row.Version)
		ids = append(ids, row.ID)
	}
	n, err := x.Tx.HcmPerGrantBasis.Update().Where(gb.IDIn(ids...), gb.TenantID(x.q.Tenant), gb.BookID(x.q.Book)).
		SetEndAt(x.Now).SetUpdatedAt(x.Now).AddVersion(1).Save(x.ctx)
	return exitCount(n, ids, err)
}

// endLinks 未结束链接只结束一次；已预约未来结束的链接保留原时刻，由依据收紧阻断。
func (x *exitSources) endLinks(log *changeBatch) error {
	ids := make([]int64, 0, len(x.links))
	for _, r := range x.links {
		if r.EndedAt != nil {
			continue
		}
		ids = append(ids, r.ID)
		log.closeRow("ACCESS_LINK", r.ID, r.Version)
	}
	if len(ids) == 0 {
		return nil
	}
	n, err := x.Tx.HcmPerAccessLink.Update().Where(hcmperaccesslink.TenantID(x.q.Tenant), hcmperaccesslink.BookID(x.q.Book),
		hcmperaccesslink.IDIn(ids...), hcmperaccesslink.EndedAtIsNil()).SetEndedAt(x.Now).AddVersion(1).SetUpdatedAt(x.Now).Save(x.ctx)
	return exitCount(n, ids, err)
}

// exitCount 避免并发导致只结束部分记录。
func exitCount(n int, ids []int64, err error) error {
	if err == nil && n != len(ids) {
		return ErrConflict
	}
	return err
}

// revokeAssignments 只结束指定分配和其范围，保留独立角色。
func (x *exitSources) revokeAssignments() error {
	ids := x.revoke["ASSIGNMENT"]
	if len(ids) == 0 {
		return nil
	}
	err := x.Tx.HcmMemberScope.Update().Where(hcmmemberscope.TenantID(x.q.Tenant), hcmmemberscope.BookID(x.q.Book),
		hcmmemberscope.AssignmentIDIn(ids...), hcmmemberscope.ValidUntilGT(x.Now), hcmmemberscope.Or(hcmmemberscope.RevokedAtIsNil(), hcmmemberscope.RevokedAtGT(x.Now))).
		SetRevokedAt(x.Now).AddVersion(1).Exec(x.ctx)
	if err != nil {
		return err
	}
	// 变更带原账套和已锁定的分配编号。
	n, err := x.Tx.HcmAssignment.Update().Where(hcmassignment.TenantID(x.q.Tenant), hcmassignment.BookID(x.q.Book), hcmassignment.IDIn(ids...)).
		SetRevokedAt(x.Now).AddVersion(1).Save(x.ctx)
	return exitCount(n, ids, err)
}

// revokePersonal 同一雇佣提供的委托、现时与预约许可一并失效。
func (x *exitSources) revokePersonal() error {
	if err := x.revokeDelegation(); err != nil {
		return err
	}
	return x.revokeDirect()
}

// revokeDelegation 委托双方的原件与来源一并收紧。
func (x *exitSources) revokeDelegation() error {
	ids := x.revoke["DELEGATION"]
	if len(ids) == 0 {
		return nil
	}
	n, err := x.Tx.HcmDelegation.Update().Where(hcmdelegation.TenantID(x.q.Tenant), hcmdelegation.BookID(x.q.Book), hcmdelegation.IDIn(ids...)).
		SetRevokedAt(x.Now).AddVersion(1).Save(x.ctx)
	return exitCount(n, ids, err)
}

// revokeDirect 直授拒绝仍由原授权系统处理，只收紧允许项来源。
func (x *exitSources) revokeDirect() error {
	ids := x.revoke["DIRECT_GRANT"]
	if len(ids) == 0 {
		return nil
	}
	n, err := x.Tx.HcmDirectGrant.Update().Where(hcmdirectgrant.TenantID(x.q.Tenant), hcmdirectgrant.BookID(x.q.Book), hcmdirectgrant.IDIn(ids...), hcmdirectgrant.Effect("ALLOW")).
		SetRevokedAt(x.Now).SetRevokeReason(x.revisionRef()).AddVersion(1).Save(x.ctx)
	return exitCount(n, ids, err)
}

// invalidateMembers 旧令牌不能依赖缓存更新才失效。按企业成员反查平台账号。
func (x *exitSources) invalidateMembers() error {
	if len(x.members) == 0 {
		return nil
	}
	ids := make([]uint32, 0, len(x.members))
	for id := range x.members {
		ids = append(ids, id)
	}
	// 无有效原成员映射不推进版本。
	rows, err := x.Tx.Membership.Query().Where(membership.TenantID(x.Actor.TenantID), membership.IDIn(ids...)).ForShare().All(x.ctx)
	if err != nil {
		return err
	}
	if len(rows) != len(ids) {
		return ErrConflict
	}
	return x.memberEpochs(rows)
}

// memberEpochs 同人多份资格只递增一次。
func (x *exitSources) memberEpochs(rows []*ent.Membership) error {
	users := map[int64]bool{}
	for _, m := range rows {
		if m.UserID == nil {
			return ErrConflict
		}
		users[int64(*m.UserID)] = true
	}
	return x.endSessions(users)
}

// endSessions 凭证版本和清退同事务提交，旧登录和续期同时过期。
func (x *exitSources) endSessions(users map[int64]bool) error {
	ids := make([]int64, 0, len(users))
	for id := range users {
		ids = append(ids, id)
	}
	// 只结束旧登录。本人仍有效的入职入口跟着升到同一代，重新登录后可以接着填。
	if err := data.KeepEntries(x.ctx, x.Tx, x.q.Tenant, ids); err != nil {
		return err
	}
	n, err := x.Tx.HcmAccountEpoch.Update().Where(hcmaccountepoch.IDIn(ids...)).AddVersion(1).SetInvalidatedAt(x.Now).Save(x.ctx)
	// 留给同一事务的后续步骤判断，避免同一账号升两代。
	x.ended = users
	return exitCount(n, ids, err)
}
