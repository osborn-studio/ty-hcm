// 撤用登记可能失败，读取侧仍须按锁内最新事实核实原用途和混件的所有份额。
package data

import (
	"context"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
)

// UseGuard 业务方先按统一顺序锁定会话、业务和对象。回调只读锁内事实，不得反向加锁。
type UseGuard struct {
	Clock  PurgeClock                                                                          // 与清除方共用 0055 逐份判定
	Scopes func(context.Context, *ent.Tx, []SecretLink) (map[SecretLink]per.PurgeScope, error) // 批量核实每件内容及混件切换情况
}

// readable 在已有密文锁内，整批加载所有用途，不能只查申请人的一份。
func (g UseGuard) readable(ctx context.Context, tx *ent.Tx, links []SecretLink) ([]*ent.HcmPerRetention, error) {
	// 普通办理可能继续更新用途，沿用清除路径的排他锁。
	return g.readBatch(ctx, tx, links, lockedUses)
}

// useLock 在同一事务中按用途编号整批锁定，不改变混件和计期的核验范围。
type useLock func(context.Context, *ent.Tx, int64, []int64) ([]*ent.HcmPerRetention, error)

// readBatch 锁定后重验全部用途，等待期间已封闭的用途不得用于交付。
func (g UseGuard) readBatch(ctx context.Context, tx *ent.Tx, links []SecretLink, lock useLock) ([]*ent.HcmPerRetention, error) {
	return g.checkBatch(ctx, tx, links, readPolicy{lock: lock})
}

// readPolicy 只有列表允许省略已失效的整件，单件读取或确认仍须全部具备依据。
type readPolicy struct {
	lock     useLock // 沿用原事务锁序
	optional bool    // 是否仅投影当前有权显示的项
}

// checkBatch 资料范围和计期依赖失败仍须拒绝整批。
func (g UseGuard) checkBatch(ctx context.Context, tx *ent.Tx, links []SecretLink, mode readPolicy) ([]*ent.HcmPerRetention, error) {
	if tx == nil || g.Clock == nil || g.Scopes == nil || len(links) == 0 {
		return nil, errSecretFault
	}
	scopes, err := g.Scopes(ctx, tx, links)
	if err != nil {
		return nil, errSecret
	}
	rows, err := mode.lock.checked(ctx, tx, links, scopes)
	if err != nil || len(rows) < len(links) {
		return nil, errSecret
	}
	// 无论单件或多件，均只向期限方提交一批完整用途。
	decisions, err := g.readDecisions(ctx, tx, rows)
	if err != nil || len(decisions) != len(rows) {
		return nil, errSecret
	}
	return mode.readableUses(rows, scopes, decisions)
}

// checked 跨企业或漏件时拒绝，非证卡项不套用证卡期限。
func (lock useLock) checked(ctx context.Context, tx *ent.Tx, links []SecretLink, scopes map[SecretLink]per.PurgeScope) ([]*ent.HcmPerRetention, error) {
	if len(links) != len(scopes) {
		return nil, errSecret
	}
	ids := make([]int64, len(links))
	for i, k := range links {
		scope, ok := scopes[k]
		if !ok || k.Tenant != links[0].Tenant || k.ID <= 0 || k.UID == "" {
			return nil, errSecret
		}
		// 号码、整卡和读数的归类不允许被降为无关资料。
		if (k.Item == "ID" || k.Item == "CARD" || k.Item == "READING") && !scope.Covers(k.Item) {
			return nil, errSecret
		}
		ids[i] = k.ID
	}
	return lock(ctx, tx, links[0].Tenant, ids)
}

// readableUses 不合并多件的混件判定，更不能因为无删除许可就反推可读。
func (mode readPolicy) readableUses(rows []*ent.HcmPerRetention, scopes map[SecretLink]per.PurgeScope, decisions map[PurgeUse]PurgeDecision) ([]*ent.HcmPerRetention, error) {
	group := make(map[int64][]*ent.HcmPerRetention)
	for _, row := range rows {
		group[row.SecretID] = append(group[row.SecretID], row)
	}
	// 按同一密文内的所有份额判定，不按同批请求合并。
	var allowed []*ent.HcmPerRetention
	for k, scope := range scopes {
		if mode.optional {
			keepRecord(k.Item, group[k.ID], decisions)
		}
		active, err := (useRules{scope: scope}).checkedUses(group[k.ID], decisions)
		if err != nil || (len(active) == 0 && !mode.optional) {
			return nil, errSecret
		}
		allowed = append(allowed, active...)
	}
	return allowed, nil
}

// keepRecord 期满清除的是证卡和照片。姓名、用工安排随办理记录保留，列表期满后仍按原有字段权限显示。
func keepRecord(item string, rows []*ent.HcmPerRetention, decisions map[PurgeUse]PurgeDecision) {
	if item != "NAME" && item != "OFFER" {
		return
	}
	// 只放行已核定期满的用途，并去掉旧截止，免得解封时再按截止拒绝。期限未明的仍不显示，已封闭的由后续判定拒绝。
	for _, row := range rows {
		k := PurgeUse{row.TenantID, row.ID, row.Version}
		if decisions[k] == PurgeExpired {
			decisions[k], row.DueAt = PurgeKeep, nil
		}
	}
}

// permitted 只出具仍有效的份额，暂缓和未决不自动扩大可见范围。
func (rules useRules) permitted(rows []*ent.HcmPerRetention, decisions map[PurgeUse]PurgeDecision) []*ent.HcmPerRetention {
	active, _ := rules.checkedUses(rows, decisions)
	return active
}

// checkedUses 只有整件已失效时才允许列表略过，错版或损坏的期限依据一律报错。
func (rules useRules) checkedUses(rows []*ent.HcmPerRetention, decisions map[PurgeUse]PurgeDecision) ([]*ent.HcmPerRetention, error) {
	plan, err := rules.evaluate(rows, decisions, false)
	if err != nil || plan.mixed {
		return nil, err
	}
	active := plan.active(rows)
	if rules.scope.Mixed && !rules.scope.Preserved {
		// 任何一份已不可见都要停读，不能只看本份的静态截止。
		if len(active) != len(rows) {
			return nil, nil
		}
		boundMixed(active)
	}
	return active, nil
}

// boundMixed 将已有的最早截止用于本次交付及提交，不写回他人的保留行。
func boundMixed(rows []*ent.HcmPerRetention) {
	var end *time.Time
	for _, row := range rows {
		for _, at := range []*time.Time{row.UseUntil, row.DueAt} {
			if at != nil && (end == nil || at.Before(*end)) {
				end = at
			}
		}
	}
	// 仅覆盖事务内查出的临时值，原数据及各份真实期限不变。
	for _, row := range rows {
		row.UseUntil = end
	}
}

// active 不能恢复已经封闭的用途，原日期边界与锁内重新判定均须满足。
func (p purgePlan) active(rows []*ent.HcmPerRetention) []*ent.HcmPerRetention {
	closed := make(map[int64]bool, len(p.revoke))
	for _, k := range p.revoke {
		closed[k.ID] = true
	}
	var active []*ent.HcmPerRetention
	for _, row := range rows {
		if !closed[row.ID] && row.State == "OPEN" && row.ClosedAt == nil && row.Version > 0 && usable(row) {
			active = append(active, row)
		}
	}
	return active
}

// current 仅允许锁定的同一账套、同一作用域唯一命中。
func (g UseGuard) current(ctx context.Context, tx *ent.Tx, q SecretRead) (*ent.HcmPerRetention, error) {
	rows, err := g.readable(ctx, tx, []SecretLink{q.Ref.Freeze()})
	if err != nil {
		return nil, err
	}
	target := soleReadUse(q, rows)
	if target == nil {
		return nil, errSecret
	}
	// 业务提交跨过绝对截止时回滚，交付侧提交后仍须复核。
	targetGuard(tx, target)
	return target, nil
}

// soleReadUse 账套与事项均需精确到唯一的有效用途。
func soleReadUse(q SecretRead, rows []*ent.HcmPerRetention) *ent.HcmPerRetention {
	var target *ent.HcmPerRetention
	for _, row := range rows {
		if row.BookID != q.Book || row.ScopeKey != q.Scope {
			continue
		}
		if target != nil {
			return nil
		}
		target = row
	}
	return target
}

// targetGuard 最后在同一事务中复核截止，不再取另一把锁。
func targetGuard(tx *ent.Tx, row *ent.HcmPerRetention) {
	tx.OnCommit(func(next ent.Committer) ent.Committer {
		return ent.CommitFunc(func(ctx context.Context, tx *ent.Tx) error {
			if ctx.Err() != nil || !usable(row) {
				return errSecret
			}
			return next.Commit(ctx, tx)
		})
	})
}

// GuardCopy 由复制方在新旧单据均获权且锁定后调用，源件不得靠普通查看许可续用。
// 不交出正文或改变用途，目标授权、原事限制和复制均由调用方在同一事务落实。
func (r SecretRepo) GuardCopy(ctx context.Context, tx *ent.Tx, q SecretRead) error {
	if tx == nil || r.Keys == nil || q.Ref.Tenant != r.Keys.tenant || r.Authorize == nil || q.Purpose != "COPY" ||
		q.User <= 0 || q.Binding <= 0 || q.Book <= 0 || q.Scope == "" {
		return errSecret
	}
	scope, err := r.Authorize(ctx, tx, q)
	if err != nil || !digestCode.MatchString(scope) {
		return secretDenied(err)
	}
	// 只解析行版本，无需加载密文。
	current, err := q.Ref.Freeze().Resolve(ctx, tx)
	if err != nil || current != q.Ref {
		return errSecret
	}
	_, err = r.Uses.current(ctx, tx, q)
	return err
}
