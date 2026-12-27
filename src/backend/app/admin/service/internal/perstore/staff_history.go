// 公司旧号只按已核准映射归并，保留每份工作的历史原主和别号。
package perstore

import (
	"slices"
	"strings"

	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
)

// StaffWork 由历史工作、工作主号和未替代的原主映射还原。
type StaffWork struct {
	TenantID        int64           // 工作所属企业
	Company         string          // 真实公司
	Root            string          // 原号主和原工作核对一致的当前根
	OriginalSubject string          // 合并前经核准映射的首位号主，未合并时沿用当前根
	Number          string          // 原格式号码
	Period          orgfacts.Period // 原工作有效期
	Confirmed       bool            // 归属明确且已确认离职
}

// StaffLookup 用于锁内复查目标公司历史，不依赖账号或门店。
type StaffLookup struct {
	TenantID     int64       // 当前企业
	Company      string      // 目标公司
	Root         string      // 别名解析后的当前根
	Start        string      // 本次拟生效当地日
	Complete     bool        // 归属、保留标记和原册均已核清
	CanRead      bool        // 有权查看原任职
	Rehire       bool        // 已知返聘、调回或启用补缺，禁止走新号
	Renamed      bool        // 原名与当前姓名不同
	NameEvidence string      // 前后姓名核实凭据
	History      []StaffWork // 原册和历史映射回查的完整关联集合
}

// Resolve 返回应沿用的公司主号，只有确认首次到该公司时才可空号送审。
func (q StaffLookup) Resolve() (string, error) {
	if err := q.validate(); err != nil {
		return "", err
	}
	return q.resolveHistory()
}

// validate 校验回查所用的范围和当地业务日。
func (q StaffLookup) validate() error {
	if q.TenantID < 1 || !staffKey(q.Company) || !staffKey(q.Root) || !q.Complete {
		return orgfacts.ErrMissing
	}
	// 使用当地日的首个生效日，和旧工作首个失效日允许相等。
	_, err := per.BusinessPeriod(q.Start, "")
	return err
}

// resolveHistory 将无档返聘与确无历史的首次入职分开。
func (q StaffLookup) resolveHistory() (string, error) {
	rows, err := q.companyHistory()
	if err != nil {
		return "", err
	}
	// 无档返聘必须先补原册，不能改作新发。
	if len(rows) == 0 && !q.Rehire {
		return "", nil
	}
	if !q.CanRead {
		return "", orgfacts.ErrForbidden
	}
	if len(rows) == 0 || q.Renamed && !staffKey(q.NameEvidence) {
		return "", orgfacts.ErrMissing
	}
	return q.latestNumber(rows)
}

// companyHistory 在同一公司按原号码查重，不将跨公司同号当作同人。
func (q StaffLookup) companyHistory() ([]StaffWork, error) {
	roots := make(map[string]string)
	var rows []StaffWork
	// 按企业和公司隔离，重号异人先核对。
	for _, w := range q.History {
		if w.TenantID != q.TenantID || w.Company != q.Company {
			continue
		}
		if root, ok := roots[w.Number]; ok && root != w.Root {
			return nil, orgfacts.ErrConflict
		}
		roots[w.Number] = w.Root
		// 仅选本人的工作，不能把他人号码转给当前根。
		if w.Root == q.Root {
			rows = append(rows, w)
		}
	}
	return rows, nil
}

// latestNumber 只接受全部已经结束且互不重叠的工作，最近一份为返聘主号。
func (q StaffLookup) latestNumber(rows []StaffWork) (string, error) {
	slices.SortFunc(rows, func(a, b StaffWork) int { return strings.Compare(a.Period.From, b.Period.From) })
	until := ""
	// 从最早的工作向后核实，不更改原始回查顺序。
	for _, w := range rows {
		if _, _, err := per.BusinessDates(w.Period, false); err != nil {
			return "", err
		}
		if !w.Confirmed || !staffKey(w.Number) || w.Period.From < until || w.Period.Until > q.Start {
			return "", orgfacts.ErrConflict
		}
		until = w.Period.Until
	}
	return rows[len(rows)-1].Number, nil
}

// NumberOnDay 含在职和历史工作，按回查日选当时的号，不用返聘主号覆盖。
func (q StaffLookup) NumberOnDay() (string, error) {
	if !q.CanRead {
		return "", orgfacts.ErrForbidden
	}
	if err := q.validate(); err != nil {
		return "", err
	}
	rows, err := q.companyHistory()
	if err != nil {
		return "", err
	}
	return staffOnDay(rows, q.Start)
}

// staffOnDay 空尾表示仍有效，缺段或同日两个主号均须人工核对。
func staffOnDay(rows []StaffWork, day string) (string, error) {
	number := ""
	for _, w := range rows {
		if _, _, err := per.BusinessDates(w.Period, true); err != nil {
			return "", err
		}
		// 只取唯一有效工作。
		if w.Period.From <= day && (w.Period.Until == "" || day < w.Period.Until) {
			if number != "" || !staffKey(w.Number) {
				return "", orgfacts.ErrConflict
			}
			number = w.Number
		}
	}
	if number == "" {
		return "", orgfacts.ErrMissing
	}
	return number, nil
}
