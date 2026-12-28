// 主岗接续使用锁内已核准组织事实，输出不携带账号或门店授权。
package directory

import (
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// MovePost 保留实际工作、任职、工资组合和份额，以核准版本为准。
type MovePost struct {
	Quota                 string          // 岗位对应的核准名额键，单位仅在本名额下唯一
	Job                   int64           // 所属雇佣
	Company, Number, Kind string          // 公司、段号和任职类别
	Store, Department     string          // 门店与部门
	Position, Grade       string          // 岗位、职级
	Terms                 PayTerms        // 核准工资组合
	Period                orgfacts.Period // 实际期间
	Share, FTE            string          // 份额及核准数量
	Unit                  string          // 实际或已预留的名额单位
	Exempt                bool            // 已由编制规则核准免占
}

// FirstDay 向岗位和编制的统一入口传完整受影响范围，沿用也须重核。
type FirstDay struct {
	Ref              MoveRef  // 职务变更核准日及原单
	Original, Target MovePost // 变更前和新岗首日
	KeepSeat         bool     // 是否沿用原占用
}

// PostMove 只处理主岗。兼岗不参与同公司调动，跨公司由工作整体处理。
type PostMove struct {
	Original, Target MovePost             // 原段、新批准段
	Route            MoveRoute            // 实际审批顺序和资格结果
	Pay              *PayRevision         // 只有待遇组合变化或另建工作时提供
	Recheck          func(FirstDay) error // 锁内重验组织、岗位、预留或免占依据
}

// PrimaryChange 同一张原单的不可拆分候选，不直接执行。
type PrimaryChange struct {
	Before, After MovePost // 原岗位截止和新岗位接续
	Last          string   // 原岗最后一日
	KeepSeat      bool     // 不重复占用原编制
	PayID         int64    // 同单新待遇编号，无变化时为零
}

// Primary 同公司仅切实际主岗，不创建工作或自动授予新范围。
func (m PostMove) Primary(g MoveGuard) (PrimaryChange, error) {
	if g.Ref.Kind != "MOVE" && g.Ref.Kind != "PROMOTE" {
		return PrimaryChange{}, roles.ErrInvalid
	}
	if m.Target.Company != g.Ref.Company || m.Target.Job != g.Ref.Job {
		return PrimaryChange{}, roles.ErrConflict
	}
	return m.propose(g)
}

// propose 与跨公司调用共用，真实资格、审批、冲突和编制任何一项失败均无候选。
func (m PostMove) propose(g MoveGuard) (PrimaryChange, error) {
	if err := g.ready(); err != nil {
		return PrimaryChange{}, err
	}
	if err := m.Route.check(g.Ref, m.Original, m.Target); err != nil {
		return PrimaryChange{}, err
	}
	d, err := m.payChange(g)
	if err != nil {
		return PrimaryChange{}, err
	}
	// 只在主体和批准完整后核对在途及预约。
	if err = g.conflicts(d, m.Target.Period.Until); err != nil {
		return PrimaryChange{}, err
	}
	return m.join(g.Ref)
}

// payChange 换单位、币种时须与核准的新金额同日生效。
func (m PostMove) payChange(g MoveGuard) (PayDifference, error) {
	required := m.Original.Terms != m.Target.Terms || g.Ref.Kind == "TRANSFER"
	if required != (m.Pay != nil) {
		return PayDifference{}, roles.ErrConflict
	}
	if !required {
		return PayDifference{}, nil
	}
	return m.payDifference(g, *m.Pay)
}

// payDifference 对照原调动单实际批准者和前后两岗工资组合。
func (m PostMove) payDifference(g MoveGuard, r PayRevision) (PayDifference, error) {
	d, err := r.Change.authorize(g, r.Review)
	if err != nil {
		return PayDifference{}, err
	}
	// 同单同岗，审批原人和工资版本必须匹配。
	if d.NewAmount && !m.Route.salary(r.Review) {
		return PayDifference{}, roles.ErrForbidden
	}
	if !r.matches(g.Ref, d) || r.Previous.Terms != m.Original.Terms || r.Next.Terms != m.Target.Terms {
		return PayDifference{}, roles.ErrConflict
	}
	return d, nil
}

// join 前岗含批准日前一天，新岗从批准日接续，不覆盖下一次已生效的任职段。
func (m PostMove) join(ref MoveRef) (PrimaryChange, error) {
	a, b := m.Original, m.Target
	if !a.validPost("PRIMARY") || !b.validPost("PRIMARY") || a.Number != ref.Segment || a.Company != ref.Company || a.Job != ref.Job || a.Number == b.Number {
		return PrimaryChange{}, roles.ErrConflict
	}
	prev, next, err := per.SplitTransfer(a.Period, ref.Day)
	if err != nil || next != b.Period {
		return PrimaryChange{}, roles.ErrConflict
	}
	keep, err := m.checkFirstDay(ref)
	if err != nil {
		return PrimaryChange{}, err
	}
	// 只缩短副本，原工作未写入。
	a.Period = prev
	return m.primaryResult(a, keep)
}

// primaryResult 在所有复核通过后才组合计划，日期无法表示时不返回任何一段。
func (m PostMove) primaryResult(a MovePost, keep bool) (PrimaryChange, error) {
	last, err := per.InclusiveLast(a.Period)
	if err != nil {
		return PrimaryChange{}, err
	}
	c := PrimaryChange{Before: a, After: m.Target, Last: last, KeepSeat: keep}
	if m.Pay != nil {
		c.PayID = m.Pay.Next.ID
	}
	return c, nil
}

// validPost 区分明确免占与缺失名额，免占资格由编制服务复核。
func (p MovePost) validPost(kind string) bool {
	return p.Terms.valid() && p.validAssignment(kind)
}

// validAssignment 任职段未存待遇单位，已生效段只按实际任职和席位核对。
func (p MovePost) validAssignment(kind string) bool {
	return moveKeys(p.Department) && p.storedAssignment(kind)
}

// storedAssignment 历史任职允许部门为空，释放只依赖对应工作、岗位、份额和名额。
func (p MovePost) storedAssignment(kind string) bool {
	if p.Job <= 0 || p.Kind != kind || !moveKeys(p.Number, p.Company, p.Store, p.Position, p.Share) {
		return false
	}
	if payrollQuantity(p.FTE) == "" {
		return false
	}
	if p.Exempt {
		return p.Unit == ""
	}
	return moveKeys(p.Quota, p.Unit)
}

// MoveSeat 原占用、预留与释放均按真实公司、名额和单位定位。
type MoveSeat struct {
	Company string // 真实雇主
	Quota   string // 名额键
	Unit    string // 名额内的单位键
}

// seat 单位号相同不代表来自同一名额。
func (p MovePost) seat() MoveSeat { return MoveSeat{Company: p.Company, Quota: p.Quota, Unit: p.Unit} }

// checkFirstDay 同公司、门店和岗位都不变且继续占用，才保留原名额。
func (m PostMove) checkFirstDay(ref MoveRef) (bool, error) {
	a, b := m.Original, m.Target
	keep := a.sameOccupiedPost(b)
	if keep && (a.seat() != b.seat() || a.Share != b.Share || payrollQuantity(a.FTE) != payrollQuantity(b.FTE)) {
		return false, roles.ErrConflict
	}
	// 换岗不能沿用刚退的实占编号，按原修订重新核准，免占不编造编号。
	if !keep && !a.Exempt && a.seat() == b.seat() || m.Recheck == nil {
		return false, roles.ErrConflict
	}
	return keep, m.Recheck(FirstDay{Ref: ref, Original: a, Target: b, KeepSeat: keep})
}

// sameOccupiedPost 换工资组时，任职段号改变不等于另设岗位。
func (p MovePost) sameOccupiedPost(next MovePost) bool {
	return p.Company == next.Company && p.Store == next.Store && p.Position == next.Position && !p.Exempt && !next.Exempt
}
