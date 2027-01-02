// 核实已有公司工作、主号及在用卡。发号、补号和换卡分别由对应业务办理。
package directory

import (
	"cmp"
	"maps"
	"slices"
	"time"
)

// ResolutionJob 原账套业务日按自然日比较，结束日不含。
type ResolutionJob struct {
	ID      int64  // 原工作
	Company string // 法定雇主
	Owner   int64  // 已核的原号主记录
	Active  bool   // 按账套和离职截止重算的在职状态
	From    string // 首个生效日
	Until   string // 首个失效日
}

// workIDs 两边所有工作均纳入授权复查，包含历史岗位。
func (f ResolutionFile) workIDs() []int64 {
	ids := make([]int64, 0, len(f.Jobs))
	for _, j := range f.Jobs {
		ids = append(ids, j.ID)
	}
	return ids
}

// active 不能按当前所选门店推断另一份档案已离职。
func (f ResolutionFile) active() bool {
	return slices.ContainsFunc(f.Jobs, func(j ResolutionJob) bool { return j.Active })
}

// currentCard 两份均在职时须有同卡结论，只有一方在用则沿用该版。
func (k ResolutionReview) currentCard() (int64, bool) {
	a, b := k.From, k.To
	// 换过卡再拆开时两边各用各的，新卡只留主档，不要求同卡。
	if k.Changed {
		return a.Card, k.Kind == "SPLIT" && a.Card >= 0 && b.Card >= 0
	}
	if !a.active() {
		a.Card = 0
	}
	if !b.active() {
		b.Card = 0
	}
	// 无法查明在用版本时停止处理。
	if a.Card < 0 || b.Card < 0 {
		return 0, false
	}
	if a.Card == 0 {
		return b.Card, true
	}
	if b.Card == 0 {
		return a.Card, true
	}
	return b.Card, a.CardBasis != "" && a.CardBasis == b.CardBasis
}

// owners 保留所有旧号，按公司确定返聘使用的主号。
func (k ResolutionReview) owners() (map[string]int64, string) {
	jobs := map[string][]ResolutionJob{}
	seen := map[int64]bool{}
	for _, f := range []ResolutionFile{k.From, k.To} {
		for _, j := range f.Jobs {
			if !j.valid() || seen[j.ID] {
				return nil, "BLOCKED"
			}
			seen[j.ID] = true
			jobs[j.Company] = append(jobs[j.Company], j)
		}
	}
	return groupOwners(jobs)
}

// groupOwners 按公司顺序确定结果，冲突原因可重现。
func groupOwners(jobs map[string][]ResolutionJob) (map[string]int64, string) {
	result := map[string]int64{}
	for _, company := range slices.Sorted(maps.Keys(jobs)) {
		owner, state := companyOwner(jobs[company])
		if state != "" {
			return nil, state
		}
		result[company] = owner
	}
	return result, ""
}

// valid 期间不能错序，未知号主不得随意发号。
func (j ResolutionJob) valid() bool {
	if j.ID <= 0 || j.Company == "" || j.Owner <= 0 {
		return false
	}
	if _, err := time.Parse(time.DateOnly, j.From); err != nil {
		return false
	}
	if j.Until == "" {
		return j.Active
	}
	_, err := time.Parse(time.DateOnly, j.Until)
	return err == nil && j.Until > j.From
}

// companyOwner 现职优先，其次最近已核工作；同公司现职并存禁止，旧号期间重叠先核清。
func companyOwner(jobs []ResolutionJob) (int64, string) {
	slices.SortFunc(jobs, func(a, b ResolutionJob) int { return cmp.Compare(a.From, b.From) })
	active := int64(0)
	for _, j := range jobs {
		if !j.Active {
			continue
		}
		if active != 0 {
			return 0, "BLOCKED"
		}
		active = j.Owner
	}
	return selectCompanyOwner(jobs, active)
}

// selectCompanyOwner 按时间顺序核对工作侧的实际归属。
func selectCompanyOwner(jobs []ResolutionJob, active int64) (int64, string) {
	for i := 1; i < len(jobs); i++ {
		before := jobs[i-1]
		if before.Until == "" || before.Until > jobs[i].From {
			return 0, "VERIFY_NUMBER"
		}
	}
	if active != 0 {
		return active, ""
	}
	return jobs[len(jobs)-1].Owner, ""
}
