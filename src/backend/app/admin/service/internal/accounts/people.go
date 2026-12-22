// B0 阶段以部署端只读的核准人员目录提供实名依据，未配置时关闭新增关联。
package accounts

import (
	"encoding/json"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"

	"go-wind-admin/app/admin/service/internal/roles"
)

// Person 同名按稳定键区别。核准引用只在后端流转。
type Person struct {
	TenantID    uint32 `json:"tenantId"`    // 企业
	BookID      string `json:"bookId"`      // 十进制账套号
	PersonKey   string `json:"personKey"`   // 核准人员键
	Name        string `json:"name"`        // 用于人工核对
	EvidenceRef string `json:"evidenceRef"` // 核准记录引用
}

// approved 每次预览和确认独立读取，不信任客户端提供的姓名或核准号。
func approved(a roles.Actor) ([]Person, error) {
	path := os.Getenv("PLAT_VERIFIED_PEOPLE_FILE")
	if path == "" {
		return nil, nil
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, ErrDirectory
	}
	defer cleanup.Finish(file.Close)
	limit := &io.LimitedReader{R: file, N: 1<<20 + 1}
	decoder := json.NewDecoder(limit)
	decoder.DisallowUnknownFields()
	var all []Person
	// 只接受不超过一兆的单一数组，损坏内容不能局部放行。
	if decoder.Decode(&all) != nil || all == nil || decoder.Decode(new(any)) != io.EOF || limit.N == 0 {
		return nil, ErrDirectory
	}
	return filterPeople(a, all)
}

// filterPeople 限定当前企业账套，歧义证据需先在来源处纠正。
func filterPeople(a roles.Actor, all []Person) ([]Person, error) {
	var result []Person
	seen := map[string]bool{}
	for _, p := range all {
		book, err := strconv.ParseInt(p.BookID, 10, 64)
		if err != nil || book <= 0 || strconv.FormatInt(book, 10) != p.BookID || p.TenantID == 0 || !textOK(p.PersonKey, 64) || !textOK(p.Name, 64) || !textOK(p.EvidenceRef, 64) {
			return nil, ErrDirectory
		}
		if p.TenantID != a.TenantID || book != a.BookID {
			continue
		}
		if seen[p.PersonKey] {
			return nil, ErrDirectory
		}
		seen[p.PersonKey] = true
		result = append(result, p)
	}
	return result, nil
}

// PeopleFilter 核准目录的显示分页，先获权再按键或姓名检索。
type PeopleFilter struct {
	Page     uint32 // 页码
	PageSize uint32 // 每页条数
	Query    string // 姓名或稳定键
}

// peoplePage 同名人员以稳定键升序排列，默认每页二十项。
func peoplePage(ps []Person, f PeopleFilter) ([]Person, int64, error) {
	q := strings.TrimSpace(f.Query)
	if f.PageSize > 100 || (q != "" && !textOK(q, 120)) {
		return nil, 0, ErrInvalid
	}
	if f.PageSize == 0 {
		f.PageSize = 20
	}
	matches := searchPeople(ps, q)
	n := int64(len(matches))
	start := min(n, int64(max(f.Page, 1)-1)*int64(f.PageSize))
	return matches[start:min(n, start+int64(f.PageSize))], n, nil
}

// searchPeople 不复用或修改原始目录顺序。
func searchPeople(ps []Person, query string) []Person {
	var matches []Person
	for _, p := range ps {
		if strings.Contains(p.Name, query) || strings.Contains(p.PersonKey, query) {
			matches = append(matches, p)
		}
	}
	sort.Slice(matches, func(i, j int) bool {
		if matches[i].Name == matches[j].Name {
			return matches[i].PersonKey < matches[j].PersonKey
		}
		return matches[i].Name < matches[j].Name
	})
	return matches
}
