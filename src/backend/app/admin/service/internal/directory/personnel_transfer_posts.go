// 原工作结束时只释放仍在使用的实际名额，已截止的历史和他司工作不变。
package directory

import (
	"cmp"
	"slices"

	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// transferShares 同一工作各实际段必须能单独定位原份额，不借支援重复释放。
type transferShares struct {
	segments map[string]bool // 段号
	units    map[string]bool // 编制单位
	shares   map[string]bool // 任职份额
}

// add 免占段保留任职份额，既不占用也不退还编制。
func (s transferShares) add(v MovePost) bool {
	if s.segments[v.Number] || s.shares[v.Share] || s.units[v.Unit] {
		return false
	}
	s.segments[v.Number], s.shares[v.Share] = true, true
	if !v.Exempt {
		s.units[v.Unit] = true
	}
	return true
}

// closeOthers 仅处理原雇佣的完整附属段集合，已结束的不延长。
func (p *TransferPlan) closeOthers(rows []MovePost) error {
	seen := transferShares{segments: map[string]bool{}, units: map[string]bool{}, shares: map[string]bool{}}
	if !seen.add(p.Primary.Before) || !seen.add(p.Primary.After) {
		return roles.ErrConflict
	}
	p.releaseUnit(p.Primary.Before)
	for _, v := range rows {
		if err := p.closeOne(v, seen); err != nil {
			return err
		}
	}
	// 明确顺序，不因仓储装载顺序改变交接。
	slices.Sort(p.Release)
	slices.SortFunc(p.Ended, func(a, b MovePost) int { return cmp.Compare(a.Number, b.Number) })
	return nil
}

// closeOne 0033 审核支援冲突。若锁内仍有未结束的非兼岗段，不能当作兼岗关闭。
func (p *TransferPlan) closeOne(v MovePost, seen transferShares) error {
	if v.Job != p.Source.Job || v.Company != p.Source.Company || v.Period.From < p.Source.Period.From {
		return roles.ErrConflict
	}
	hit, err := per.TransferAffected(v.Period, p.Ref.Day)
	if err != nil || !hit {
		return err
	}
	if !v.validPost("PART_TIME") || !seen.add(v) {
		return roles.ErrConflict
	}
	// 未来预约不能生成空的兼岗，核准日期之前的部分原样保留。
	v.Period, _, err = per.SplitTransfer(v.Period, p.Ref.Day)
	if err != nil {
		return err
	}
	p.Ended = append(p.Ended, v)
	p.releaseUnit(v)
	return nil
}

// releaseUnit 调出后的剩余名额只按原先实占统计。
func (p *TransferPlan) releaseUnit(v MovePost) {
	if !v.Exempt {
		p.Release = append(p.Release, v.Unit)
	}
}
