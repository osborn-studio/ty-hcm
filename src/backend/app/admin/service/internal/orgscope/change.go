// Package orgscope 按企业组织的稳定编号收窄原有授权，禁止按名称猜测或新增成员权限。
package orgscope

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strconv"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmmemberscope"
	"go-wind-admin/app/admin/service/internal/grantbasis"
	"go-wind-admin/app/admin/service/internal/orgperiod"
)

// ErrInvalid 不向外暴露哪个账套或范围不完整。
var ErrInvalid = errors.New("组织范围核验依据不完整")

// Change 在已核准的组织变更事务内收回原路径上的个人范围。
type Change struct {
	TenantID uint32    // 企业编号
	At       time.Time // 生效时刻，未来时刻表示预约收回
	IDs      []uint32  // 已变化节点及原分支下级
}

// moved 组织名称和负责人变更本身不影响成员的明示范围。
func moved(a, b orgperiod.Node) bool {
	return a.ParentID != b.ParentID || a.Kind != b.Kind || a.Brand != b.Brand || a.Status != b.Status || a.MergeID != b.MergeID
}

// Affected 在已核验的历史视图上按原始分支向下展开，不向新上级赋权。
func Affected(before, after map[uint32]orgperiod.Node) []uint32 {
	children := map[uint32][]uint32{}
	seen := map[uint32]bool{}
	// 新增组织没有可以直接继承的历史范围。
	for id, n := range before {
		children[n.ParentID] = append(children[n.ParentID], id)
		if next, exists := after[id]; !exists || moved(n, next) {
			seen[id] = true
		}
	}
	queue := slices.Collect(maps.Keys(seen))
	// 同一次父子变动只核对一份稳定编号。
	for i := 0; i < len(queue); i++ {
		for _, id := range children[queue[i]] {
			if !seen[id] {
				seen[id] = true
				queue = append(queue, id)
			}
		}
	}
	slices.Sort(queue)
	return queue
}

// Close 只缩短仍生效或预约的叶级范围，已关闭的原关系保持不变。
func Close(ctx context.Context, tx *ent.Tx, c Change) (int, error) {
	if ctx == nil || tx == nil || c.TenantID == 0 || c.At.IsZero() {
		return 0, ErrInvalid
	}
	if len(c.IDs) == 0 {
		return 0, nil
	}
	keys := make([]string, len(c.IDs))
	// 数字键须为十进制平台组织编号，工资组、本人和管理资格均不参与。
	for i, id := range c.IDs {
		if id == 0 {
			return 0, ErrInvalid
		}
		keys[i] = strconv.FormatUint(uint64(id), 10)
	}
	return c.closeScopes(ctx, tx, keys)
}

// closeScopes 同一组织变动下两种授权均按旧分支收回，事务由外层统一回滚。
func (c Change) closeScopes(ctx context.Context, tx *ent.Tx, keys []string) (int, error) {
	kinds := []string{"GROUP", "COMPANY", "DEPARTMENT", "STORE"}
	// 生效前已预约撤销的记录保留更早时刻，不改写原有效期。
	scopes, err := tx.HcmMemberScope.Update().Where(hcmmemberscope.TenantID(int64(c.TenantID)),
		hcmmemberscope.ScopeKindIn(kinds...), hcmmemberscope.ScopeKeyIn(keys...),
		hcmmemberscope.ValidUntilGT(c.At), hcmmemberscope.Or(hcmmemberscope.RevokedAtIsNil(), hcmmemberscope.RevokedAtGT(c.At))).
		SetRevokedAt(c.At).AddVersion(1).Save(ctx)
	if err != nil {
		return 0, err
	}
	direct, err := c.closeDirect(ctx, tx, kinds, keys)
	if err != nil {
		return 0, err
	}
	return scopes + direct, nil
}

// closeDirect 按原组织范围结束直授与来源，保留原办理人和个人操作历史。
func (c Change) closeDirect(ctx context.Context, tx *ent.Tx, kinds, keys []string) (int, error) {
	ids, err := tx.HcmDirectGrant.Query().Where(hcmdirectgrant.TenantID(int64(c.TenantID)),
		hcmdirectgrant.ScopeKindIn(kinds...), hcmdirectgrant.ScopeKeyIn(keys...),
		hcmdirectgrant.ValidUntilGT(c.At), hcmdirectgrant.Or(hcmdirectgrant.RevokedAtIsNil(), hcmdirectgrant.RevokedAtGT(c.At))).IDs(ctx)
	if err != nil || len(ids) == 0 {
		return 0, err
	}
	direct, err := tx.HcmDirectGrant.Update().Where(hcmdirectgrant.IDIn(ids...)).SetRevokedAt(c.At).AddVersion(1).Save(ctx)
	if err != nil {
		return 0, err
	}
	return direct, (grantbasis.Ending{Tenant: int64(c.TenantID), Kind: grantbasis.Direct, Rows: ids, At: c.At}).Close(ctx, tx)
}
