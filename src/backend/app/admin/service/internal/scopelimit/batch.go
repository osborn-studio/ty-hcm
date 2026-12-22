// 企业模板在外层管理锁和同一笔 Ent 事务内整批修订角色上限。
package scopelimit

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmgrant"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ApplyBatch 所有事项共享企业、角色和判定时刻。调用方遇错必须回滚。
func ApplyBatch(ctx context.Context, tx *ent.Tx, inputs []Input) error {
	if tx == nil {
		return roles.ErrInvalid
	}
	if len(inputs) == 0 {
		return nil
	}
	b := batch{ctx: ctx, tx: tx, first: inputs[0]}
	// 校验整单后一次加载最近修订。
	if err := b.prepare(inputs); err != nil {
		return err
	}
	grants, err := b.replace()
	if err != nil {
		return err
	}
	// 已有成员范围随旧版收窄，平台投影按全企业所有账套汇总。
	if err = b.transfer(grants); err != nil {
		return err
	}
	return b.project()
}

// ruleKey 一项规则可以出现在不同账套。
type ruleKey struct {
	book int64  // 生效账套
	rule string // 角色及资源动作摘要
}

// batch 不包含平台管理与个人拒绝的修订。
type batch struct {
	ctx         context.Context // 事务上下文
	tx          *ent.Tx         // 外层事务
	first       Input           // 公共企业、角色和时刻
	rows        []*revision     // 按输入顺序组装
	closeIDs    []int64         // 已开放的旧修订
	permissions []int64         // 新旧投影
}

// prepare 预先排除重复规则或混用其他角色的批次。
func (b *batch) prepare(inputs []Input) error {
	keys := make(map[ruleKey]*revision, len(inputs))
	var books []int64
	var names []string
	for _, in := range inputs {
		k := ruleKey{in.BookID, Rule(in.RoleID, in.Resource, in.Action)}
		if keys[k] != nil || !b.accepts(in) {
			return roles.ErrInvalid
		}
		// 编号从首版开始，已有版由下一步统一补齐。
		row := &revision{Input: in, ctx: b.ctx, tx: b.tx, number: 1}
		keys[k] = row
		b.rows = append(b.rows, row)
		b.permissions = append(b.permissions, in.PermissionID)
		books = append(books, k.book)
		names = append(names, k.rule)
	}
	return b.history(keys, books, names)
}

// accepts 同一笔模板变更不能跨企业或者改变判定时刻。
func (b *batch) accepts(in Input) bool {
	return in.valid() && in.TenantID == b.first.TenantID && in.RoleID == b.first.RoleID && in.At.Equal(b.first.At)
}

// history 旧修订只参与编号，不能追溯重写。仍生效的歧义记录须先处置。
func (b *batch) history(keys map[ruleKey]*revision, books []int64, names []string) error {
	rows, err := b.tx.HcmGrant.Query().Where(hcmgrant.TenantID(b.first.TenantID),
		hcmgrant.BookIDIn(books...), hcmgrant.RuleKeyIn(names...)).Order(ent.Desc(hcmgrant.FieldRevisionNo)).All(b.ctx)
	if err != nil {
		return err
	}
	// 两组查询条件只用于批量筛选，准确匹配需要完整组合。
	for _, g := range rows {
		row := keys[ruleKey{g.BookID, g.RuleKey}]
		if row == nil {
			continue
		}
		if err = b.previous(row, g); err != nil {
			return err
		}
	}
	return nil
}

// previous 拒绝覆盖其他角色、拒绝规则和预约修订。
func (b *batch) previous(r *revision, g *ent.HcmGrant) error {
	active := cutoff(g.ValidUntil, g.RevokedAt).After(r.At)
	if r.previous != nil {
		if active {
			return roles.ErrConflict
		}
		return nil
	}
	// 不接管身份或用途不一致的旧规则。
	if g.RoleID != r.RoleID || g.ResourceCode != r.Resource || g.ActionCode != r.Action || g.Effect != "ALLOW" || g.ValidFrom.After(r.At) {
		return roles.ErrConflict
	}
	r.number, r.previous = g.RevisionNo+1, g
	b.permissions = append(b.permissions, g.PermissionID)
	if active {
		if !MatchesProfile(g, r.Profile) {
			return roles.ErrConflict
		}
		b.closeIDs = append(b.closeIDs, g.ID)
	}
	return nil
}

// replace 关闭仍生效的旧版本，保留原有效期和历史。
func (b *batch) replace() ([]*ent.HcmGrant, error) {
	var creates []*ent.HcmGrantCreate
	for _, r := range b.rows {
		c, err := r.buildGrant(b.tx, r.number)
		if err != nil {
			return nil, err
		}
		creates = append(creates, c)
	}
	// 同一截止时刻关闭旧授权。
	if len(b.closeIDs) > 0 {
		err := b.tx.HcmGrant.Update().Where(hcmgrant.TenantID(b.first.TenantID),
			hcmgrant.RoleID(b.first.RoleID), hcmgrant.IDIn(b.closeIDs...)).SetRevokedAt(b.first.At).AddVersion(1).Exec(b.ctx)
		if err != nil {
			return nil, err
		}
	}
	return b.tx.HcmGrant.CreateBulk(creates...).Save(b.ctx)
}
