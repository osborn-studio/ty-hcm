// 开账人员、首管资格和账套范围均在写锁内按本企业核验。
package bookopening

import (
	"context"
	"go-wind-admin/app/admin/service/internal/adminseed"
	"go-wind-admin/app/admin/service/internal/bookrule"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmbookorg"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/data/ent/role"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"time"
)

// memberOf 不承认跨企业账号、停用成员和同一企业内不唯一的有效成员。
func memberOf(ctx context.Context, tx *ent.Tx, tenant, uid uint32) (uint32, error) {
	now := time.Now()
	ok, err := tx.User.Query().Where(user.ID(uid), user.TenantID(tenant), user.StatusEQ(user.StatusNormal), user.DeletedAtIsNil(),
		user.Or(user.LockedUntilIsNil(), user.LockedUntilLTE(now))).Exist(ctx)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, ErrForbidden
	}
	return tx.Membership.Query().Where(membership.TenantID(tenant), membership.UserID(uid), membership.DeletedAtIsNil(), membership.StatusEQ(membership.StatusActive),
		membership.Or(membership.StartAtIsNil(), membership.StartAtLTE(now)), membership.Or(membership.EndAtIsNil(), membership.EndAtGT(now))).OnlyID(ctx)
}

// create 一次授权只建立新账套的最小后台配置权，不读取原账套业务权限。
func (req *application) create(ctx context.Context, tx *ent.Tx, p *ent.HcmProvision) (int64, error) {
	r := req.grant
	mid, err := memberOf(ctx, tx, r.TenantID, r.AdminID)
	if err != nil {
		return 0, err
	}
	verified, err := verifiedRecipients(ctx, tx.Client(), []approval{r})
	if err != nil {
		return 0, err
	}
	if mid != r.AdminMemberID || len(verified) != 1 {
		return 0, ErrForbidden
	}
	rid, err := tx.Role.Query().Where(role.TenantID(r.TenantID), role.Code("platform:admin")).OnlyID(ctx)
	if err != nil {
		return 0, err
	}
	in := adminseed.Input{TenantID: r.TenantID, UserID: r.AdminID, MembershipID: mid, RoleID: rid,
		Code: req.in.Code, Name: req.in.Name, TimeZone: p.TimeZone, Evidence: r.Evidence, From: r.From, Until: r.Until}
	return req.extend(ctx, tx, in, adminseed.Opener{UserID: req.a.UserID, MemberID: req.a.MembershipID, Epoch: req.a.Epoch})
}

// checkRange 限定同企业原根。已接入历史的企业仅在当前时刻核对 Holo 现状。
func (req *application) checkRange(ctx context.Context, tx *ent.Tx, p *ent.HcmProvision, versioned bool) error {
	tree, err := loadTree(ctx, tx.Client(), req.a.TenantID)
	if err != nil {
		return err
	}
	r := req.grant
	if !tree.contains(uint32(p.RootOrgID), r.OrgID) {
		return ErrForbidden
	}
	// 不再用今日归属扩大已结束的旧映射。没有时间线的企业沿用原判定。
	rows, err := req.originalMappings(ctx, tx, versioned)
	if err != nil {
		return err
	}
	all := tree.mappings(rows)
	all = append(all, bookrule.Mapping{TenantID: p.TenantID, BookID: p.InitialBookID, Units: tree.units(r.OrgID, r.Children),
		Purpose: r.Purpose, Business: r.Business, From: r.From})
	if bookrule.Check(all) != nil {
		return ErrConflict
	}
	return nil
}

// originalMappings 现状核对与分段核对都受同一企业锁保护。
func (req *application) originalMappings(ctx context.Context, tx *ent.Tx, versioned bool) ([]*ent.HcmBookOrg, error) {
	r := req.grant
	query := tx.HcmBookOrg.Query().Where(hcmbookorg.TenantID(int64(req.a.TenantID)), hcmbookorg.Business(r.Business))
	at := r.From
	// 过去及预约部分在新映射入库后由各自业务日的组织版本复验。
	if versioned {
		at = time.Now().UTC()
		query.Where(hcmbookorg.ValidFromLTE(at))
	}
	return query.Where(hcmbookorg.Or(hcmbookorg.ValidUntilIsNil(), hcmbookorg.ValidUntilGT(at))).All(ctx)
}

// mappings 每条历史映射使用自己的有效期，禁止将汇总当作主核算。
func (t tree) mappings(rows []*ent.HcmBookOrg) []bookrule.Mapping {
	result := make([]bookrule.Mapping, 0, len(rows))
	for _, m := range rows {
		v := bookrule.Mapping{TenantID: m.TenantID, BookID: m.BookID, Purpose: m.Purpose, Business: m.Business, From: m.ValidFrom,
			Units: t.units(uint32(m.OrgID), m.IncludeChildren)}
		if m.ValidUntil != nil {
			v.Until = *m.ValidUntil
		}
		result = append(result, v)
	}
	return result
}

// units 按稳定编号展开有效下级，父组织本身也不得重复核算。
func (t tree) units(id uint32, children bool) []int64 {
	if t[id] == nil {
		return nil
	}
	result := []int64{int64(id)}
	if !children {
		return result
	}
	// 在内存里展开整棵分支，超出节点数说明成环。
	byParent := t.children()
	for i := 0; i < len(result); i++ {
		if len(result) > len(t) {
			return nil
		}
		for _, child := range byParent[uint32(result[i])] {
			result = append(result, int64(child))
		}
	}
	return result
}

// children 建立有效下级索引，不在遍历中查询数据库。
func (t tree) children() map[uint32][]uint32 {
	byParent := map[uint32][]uint32{}
	for _, n := range t {
		if n.ParentID != nil {
			byParent[*n.ParentID] = append(byParent[*n.ParentID], n.ID)
		}
	}

	return byParent
}
