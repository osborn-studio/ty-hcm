// 编制只计算核准额度下的单位及日期差额，调用方负责锁内重读和最终持久化。
package per

import (
	"errors"
	"strings"

	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// SeatNeed 由同一企业的核准工作还原，Job 跨改期保持不变，兼岗与主岗分别计算。
type SeatNeed struct {
	Job    string          // 稳定工作岗位来源
	Kind   string          // 主岗、兼岗或支援
	Quota  string          // 已核定公司、门店、岗位对应的稳定额度
	Period orgfacts.Period // 本次需要的期间
	Scope  orgfacts.Period // 受影响的新旧期间并集，默认仅处理新期间
	FTE    string          // 已核份额，零与缺失不同
	Labor  bool            // 当期为核准劳务类型
	Exempt bool            // 明确申请免占
	Reason string          // 免占依据
}

// SeatLimit 仅含未替代并已落在有效岗位版内的核准额度。
type SeatLimit struct {
	Quota   string          // 稳定额度
	Period  orgfacts.Period // 有效期间
	Limit   int32           // 允许单位一至核准上限
	Version int64           // 核准版号
}

// SeatPart 表示按当地日切出的有效单位，原记录不作就地裁切。
type SeatPart struct {
	Job    string          // 所属工作岗位来源
	Quota  string          // 核准额度
	Unit   int32           // 从一开始的单位
	Period orgfacts.Period // 使用期间
}

// SeatDelta 提交仅预留 Add，生效才退 Release，满额时整单不返回差额。
type SeatDelta struct {
	Add     []SeatPart // 新增占用
	Keep    []SeatPart // 继续沿用
	Release []SeatPart // 生效后不再使用
}

// required 占用与份额分开判断，不允许用空份额、非法类型或缺原因的免占绕过校验。
func (q SeatNeed) required() (bool, error) {
	if q.Job == "" || q.Quota == "" || !validWindow(q.Period) {
		return false, orgfacts.ErrInvalid
	}
	if _, err := Quantity(q.FTE); err != nil {
		return false, err
	}
	// 支援沿用派出份额，不建临时单位。
	if q.Kind == "SECONDMENT" && q.Period.Until != "" && !q.Exempt {
		return false, nil
	}
	if q.Kind != "PRIMARY" && q.Kind != "PART_TIME" {
		return false, orgfacts.ErrInvalid
	}
	if q.Exempt && (!q.Labor || strings.TrimSpace(q.Reason) == "") {
		return false, orgfacts.ErrInvalid
	}
	return !q.Exempt, nil
}

// PlanSeats 使用锁内完整快照，不能按当前操作人的可见范围过滤其他预留。
func PlanSeats(needs []SeatNeed, limits []SeatLimit, rows []SeatPart) (SeatDelta, error) {
	var delta SeatDelta
	if len(needs) == 0 {
		return delta, orgfacts.ErrMissing
	}
	// 同一整单的后续岗位也要减去前面已计算的新增占用。
	for i, q := range needs {
		if q.duplicates(needs[:i]) {
			return SeatDelta{}, orgfacts.ErrConflict
		}
		if err := delta.change(q, limits, rows); err != nil {
			return SeatDelta{}, err
		}
	}
	return delta, nil
}

// duplicates 重送由修订核对，同一批同岗重复需求不静默折叠。
func (q SeatNeed) duplicates(prior []SeatNeed) bool {
	for _, p := range prior {
		if p.Job == q.Job && intersectsWindow(q.impact(), p.impact()) {
			return true
		}
	}
	return false
}

// ErrZeroCapacity 表示有且仅有一个有效核准版且额度明确为零。
var ErrZeroCapacity = errors.New("编制为 0")

// limit 单个日期切片必须有唯一核准版，区分未核准和明确的零额度。
func (q SeatNeed) limit(limits []SeatLimit) (int32, error) {
	n := int32(-1)
	for _, l := range limits {
		if l.Quota != q.Quota || !periodCovers(l.Period, q.Period) {
			continue
		}
		// 同一额度在该期间只能有一个有效核准上限。
		if n >= 0 || l.Version < 1 || l.Limit < 0 {
			return 0, orgfacts.ErrConflict
		}
		n = l.Limit
	}
	if n < 0 {
		return 0, orgfacts.ErrMissing
	}
	if n == 0 {
		return 0, ErrZeroCapacity
	}
	return n, nil
}

// SeatGap 仅供授权后定位缺额的岗位和期间，错误文本不包含受限数据。
type SeatGap struct {
	Quota  string          // 缺额的稳定额度
	Period orgfacts.Period // 最早的缺口
	Cause  error           // 零额度、缺版、满额或既有占用冲突
}

// Error 仅暴露固定原因。
func (g *SeatGap) Error() string {
	if errors.Is(g.Cause, ErrZeroCapacity) {
		return ErrZeroCapacity.Error()
	}
	return "岗位编制不可用"
}

// Unwrap 支持调用方按原因分类。
func (g *SeatGap) Unwrap() error { return g.Cause }

// impact 只有明确核准改期范围时才会处理新期间以外的旧单位。
func (q SeatNeed) impact() orgfacts.Period {
	if q.Scope == (orgfacts.Period{}) {
		return q.Period
	}
	return q.Scope
}

// change 退旧仅生成生效时的差额，不提前计入可用数。
func (d *SeatDelta) change(q SeatNeed, limits []SeatLimit, rows []SeatPart) error {
	required, err := q.required()
	if err != nil {
		return err
	}
	if !validWindow(q.impact()) || !periodCovers(q.impact(), q.Period) {
		return orgfacts.ErrInvalid
	}
	// 支援绝不能释放派出段的占用。
	if q.Kind == "SECONDMENT" {
		return nil
	}
	if err = d.retireOld(q, rows, required); err != nil || !required {
		return err
	}
	return d.reserve(q, limits, rows)
}

// retireOld 保留本次岗位范围外的全部记录。
func (d *SeatDelta) retireOld(q SeatNeed, rows []SeatPart, required bool) error {
	for _, row := range rows {
		if row.Job != q.Job {
			continue
		}
		if err := d.retire(q, row, required); err != nil {
			return err
		}
	}
	return nil
}

// retire 只在核准影响区间内标记不再占用的部分，原行原值不变。
func (d *SeatDelta) retire(q SeatNeed, row SeatPart, required bool) error {
	parts, err := timelineParts(q.impact(), []orgfacts.Period{q.Period, row.Period})
	if err != nil {
		return err
	}
	if row.Unit < 1 || row.Quota == "" {
		return orgfacts.ErrInvalid
	}
	// 未变更岗位继续使用原单位，其他部分在生效时才释放。
	for _, p := range parts {
		if !periodCovers(row.Period, p) || required && q.Quota == row.Quota && periodCovers(q.Period, p) {
			continue
		}
		release := row
		release.Period = p
		d.Release = append(d.Release, release)
	}
	return nil
}
