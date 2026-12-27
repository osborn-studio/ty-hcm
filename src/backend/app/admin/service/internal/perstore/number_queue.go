// 核号重排只处理同一公司完整的未办结申请，改期不另排一笔。
package perstore

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// NumberCandidate 由原始受理、号主和已回查的执行结果还原。
type NumberCandidate struct {
	CaseID   int64     // 原申请
	Revision int64     // 本次送审修订
	AcceptNo string    // 公司唯一受理号
	Seq      int64     // 原受理序，同一时刻取先到者
	At       time.Time // 原受理时刻
	Approved bool      // 已批准待办
	Reuse    bool      // 本人旧号和批准身份已核实一致
	Unknown  bool      // 尚未核清在途、执行或号主
}

// NumberQueue 保存新一代资格，不能将暂缺当作真实用尽。
type NumberQueue struct {
	Results   map[int64]string // 按送审修订返回资格及业务处理动作
	Available int              // 已分配给旧单之后的新收余额
	Exhausted bool             // 双人核准最大号达到上限
}

// ReviewNumberQueue 核清全部在途和核准上限后才能重建资格。
func ReviewNumberQueue(r StaffSeriesReview, rows []NumberCandidate) (NumberQueue, error) {
	if _, err := r.Check(nil); err != nil {
		return NumberQueue{}, err
	}
	if err := checkCandidates(rows); err != nil {
		return NumberQueue{}, err
	}
	return r.rebuild(rows), nil
}

// rebuild 不改原受理顺序，只对副本排序。
func (r StaffSeriesReview) rebuild(rows []NumberCandidate) NumberQueue {
	queue := slices.Clone(rows)
	slices.SortFunc(queue, func(a, b NumberCandidate) int {
		if order := a.At.Compare(b.At); order != 0 {
			return order
		}
		return cmp.Compare(a.Seq, b.Seq)
	})
	result := NumberQueue{Results: make(map[int64]string), Available: StaffLimit - int(r.VerifiedMax), Exhausted: r.VerifiedMax == StaffLimit}
	for _, c := range queue {
		result.Results[c.Revision] = result.assign(c)
	}
	return result
}

// checkCandidates 受理号、受理序、修订和原申请各自唯一，不通过去重掩盖差异。
func checkCandidates(rows []NumberCandidate) error {
	cases, versions, seq := map[int64]bool{}, map[int64]bool{}, map[int64]bool{}
	numbers := make(map[string]bool)
	for _, c := range rows {
		if c.Unknown || c.CaseID < 1 || c.Revision < 1 || c.Seq < 1 || c.At.IsZero() || strings.TrimSpace(c.AcceptNo) == "" {
			return orgfacts.ErrMissing
		}
		if cases[c.CaseID] || versions[c.Revision] || seq[c.Seq] || numbers[c.AcceptNo] {
			return orgfacts.ErrConflict
		}
		cases[c.CaseID], versions[c.Revision], seq[c.Seq], numbers[c.AcceptNo] = true, true, true, true
	}
	return nil
}

// assign 重核后按本人旧号、可用额度和批准阶段分别处置。
func (q *NumberQueue) assign(c NumberCandidate) string {
	switch {
	case c.Reuse:
		return "REUSE"
	case q.Available > 0:
		q.Available--
		return "RESERVED"
	// 未批且不足直接退回，已批还要区分暂缺与用尽。
	case !c.Approved:
		return "RETURNED"
	case q.Exhausted:
		return "BLOCKED"
	default:
		return "WAITING"
	}
}
