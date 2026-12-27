// 号段保留首次核准的不可变引用，计数器仅能沿同一公司已核准的连续后继链推进。
package data

import (
	"context"
	"encoding/json"
	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// staffChain 只收当前公司号段的连贯版本，提前发布也须按办理日核实原件。
type staffChain map[int64]*ent.HcmPerPolicy

// checkCounter 校验当天适用的版本，取号时仍用原计数器指向的版本作并发核对。
func (scope staffPolicyScope) checkCounter(ctx context.Context, tx *ent.Tx, s *ent.HcmPerSeries, r perstore.NumberRule) error {
	if s.PolicyID == r.PolicyID {
		return checkStaffPolicy(ctx, tx, r, scope)
	}
	latest, err := tx.HcmPerPolicy.Get(ctx, r.PolicyID)
	if err != nil {
		return err
	}
	rows, err := staffLineage(ctx, tx, s, latest)
	if err != nil {
		return err
	}
	// 只允许采用连续已确认版本，不根据计数器推测有效日。
	for _, row := range rows {
		if scope.effective(row) {
			return scope.validate(row, r)
		}
	}
	return perstore.ErrSeriesPolicy
}

// staffLineage 一次读取同一政策的各版，拒绝跳版、换公司或把另一序列绑定到本公司。
func staffLineage(ctx context.Context, tx *ent.Tx, s *ent.HcmPerSeries, last *ent.HcmPerPolicy) (staffChain, error) {
	rows, err := tx.HcmPerPolicy.Query().Where(p.TenantID(s.TenantID), p.PolicyKey(last.PolicyKey), p.Kind("NUMBER"), p.State("CONFIRMED"), p.VoidedAtIsNil()).All(ctx)
	if err != nil {
		return nil, err
	}
	candidates := staffChain{}
	for _, row := range rows {
		candidates[row.ID] = row
	}
	var spec staffSpec
	if json.Unmarshal(last.Spec, &spec) != nil || spec.Company != s.CompanyKey || spec.Prefix != s.Prefix || spec.Width != 5 {
		return nil, perstore.ErrSeriesChanged
	}
	return candidates.collect(s.PolicyID, last.ID, spec)
}

// collect 只走数据库登记的后继，不能从政策同名或时间凑巧相邻推断采用关系。
func (rows staffChain) collect(id, last int64, want staffSpec) (staffChain, error) {
	chain := staffChain{}
	for row := rows[id]; row != nil && chain[row.ID] == nil; row = rows[id] {
		var spec staffSpec
		if json.Unmarshal(row.Spec, &spec) != nil || spec != want {
			break
		}
		chain[row.ID] = row
		if row.ID == last && row.ClosedBy == nil {
			return chain, nil
		}
		// 核准旧版的止日必须恰好是新版起日。
		if row.ClosedBy == nil || row.ValidUntil == nil {
			break
		}
		id = *row.ClosedBy
		if rows[id] == nil || !row.ValidUntil.Equal(rows[id].ValidFrom) {
			break
		}
	}
	return nil, perstore.ErrSeriesChanged
}
