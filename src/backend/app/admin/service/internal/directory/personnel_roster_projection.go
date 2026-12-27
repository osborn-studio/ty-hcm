// 名册逐行保留各项独立的查阅依据，只合并同一可见期间的列用途。
package directory

import (
	"slices"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// rosterProjection 仅供列显示和查询，不构造可用于办理、审批或薪酬的授权。
type rosterProjection []rosterPermit

// mode 取已核准的最大可见程度。旧姓名掩码不构成原文资格。
func (v rosterProjection) mode(key string) string {
	mode := ""
	for _, p := range v {
		switch p.mode(key) {
		case "read":
			return "read"
		case "masked":
			if key != "name" {
				mode = "masked"
			}
		}
	}
	return mode
}

// single 计量和导出仅用一份可独自覆盖查询的授权，优先原名册。原单信息按同一行的列权限展示。
func (v rosterProjection) single(q *api.PersonnelRosterQuery) rosterPermit {
	for _, action := range []string{"roster", "handle", "storeView"} {
		for _, p := range v {
			if p.Action == action && (rosterProjection{p}).canQuery(q) {
				return p
			}
		}
	}
	// 只有多种查阅职责共同可见的查询不能据此取得其他用途。
	return rosterPermit{}
}

// observationReaders 在同一真实任职上独立检查对象、工资组、期间、职责、本人和状态。
func (x *rosterSession) observationReaders(f rosterFact) (rosterProjection, []string) {
	var readers rosterProjection
	var bounds []string
	for _, p := range x.permits {
		if p.Company == "" || p.Company != f.raw.Company || !rosterReader(p.Action) || !p.matches(f.raw.Store, f.raw.PayGroup) {
			continue
		}
		period, ok := rosterClip(x.span, p.Period, f.span)
		if !ok || !p.visible(x.access.q, f, period.From) {
			continue
		}
		// 只有这份授权自身覆盖的日期才能贡献字段。
		readers = append(readers, p)
		bounds = append(bounds, period.From, period.Until)
	}
	slices.Sort(bounds)
	return readers, slices.Compact(bounds)
}

// covering 只在连续区间内查阅。两段授权之间的空档不可见。
func (v rosterProjection) covering(span orgfacts.Period) rosterProjection {
	var result rosterProjection
	for _, p := range v {
		if p.Period.From <= span.From && (p.Period.Until == "" || p.Period.Until >= span.Until) {
			result = append(result, p)
		}
	}
	return result
}
