package agentread

import (
	"net/http"
	"net/url"
	"strconv"

	"go-wind-admin/app/admin/service/internal/agentaccess"
)

// 翻页的默认值和上限，和接口约定一致。
const (
	firstPage   = 1       // 不带页数时取第一页
	defaultSize = 20      // 不带条数时每页 20 条
	maxSize     = 100     // 每页最多 100 条
	maxPage     = 1000000 // 页数上限，避免相乘溢出
)

// page 第几页和每页条数，都从 1 开始。
type page struct {
	number int // 第几页
	size   int // 每页条数
}

// listing 一份已经排好先后的完整列表，切页以后才逐行转换。
type listing struct {
	total int           // 本人可见的总数
	row   func(int) any // 按序号转换一行
}

// parsePage 只认两个参数，其他参数、重复的参数和正文都按参数错误处理。
func parsePage(r *http.Request, paged bool) (page, error) {
	p := page{number: firstPage, size: defaultSize}
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || r.ContentLength != 0 || !paged && len(query) > 0 {
		return p, agentaccess.ErrParameter
	}
	// 地址里的每个参数都要认识，值也要合规。
	for key, values := range query {
		switch key {
		case "page":
			p.number, err = count(values, maxPage)
		case "pageSize":
			p.size, err = count(values, maxSize)
		default:
			err = agentaccess.ErrParameter
		}
		// 有一个不对就整体拒绝。
		if err != nil {
			return p, err
		}
	}
	return p, nil
}

// count 空值、零、符号、非数字和重复的参数都不接受，不悄悄换成默认值。
func count(values []string, limit int) (int, error) {
	n, err := strconv.ParseUint(values[0], 10, 32)
	if err != nil || len(values) != 1 || n == 0 || n > uint64(limit) {
		return 0, agentaccess.ErrParameter
	}
	return int(n), nil
}

// cut 取出这一页。超过最后一页时是空列表，总数照写。
func (p page) cut(rows *listing) answer {
	first := min((p.number-1)*p.size, rows.total)
	last := min(first+p.size, rows.total)
	data := make([]any, 0, last-first)
	for i := first; i < last; i++ {
		data = append(data, rows.row(i))
	}
	more := last < rows.total
	return answer{data: data, meta: agentaccess.Meta{Page: p.number, PageSize: p.size, Total: &rows.total, HasMore: &more}}
}
