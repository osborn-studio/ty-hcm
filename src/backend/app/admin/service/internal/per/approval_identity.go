// 独立审批的自然人回避同时比较原键和服务端已核准别名，只筛候选，不改写任何原键、身份、授权或委托。
package per

import (
	"slices"
	"strings"
	"unicode/utf8"

	"go-wind-admin/app/admin/service/internal/flow"
)

// independentBusiness 是人事审批的业务码；其他业务没有核准别名的依据。
const independentBusiness = "PER"

// IndependentResolution 在 flowroute.Build 之后、flow.Decide 之前使用：先按原键及核准别名滤除自审候选，
// 再把剩余候选交 flow.Resolve 统一核对越店、有效期、授权、无人和歧义。不修改入参；核对未通过时仍返回
// 过滤后的候选，便于调用方沿用固定流程的原因。
func IndependentResolution(r flow.Resolution, aliases map[string]string) (flow.Resolution, error) {
	out, err := IndependentCandidates(r, aliases)
	if err != nil {
		return flow.Resolution{}, err
	}
	// 原指派和组织流程仍要求唯一办理人。
	_, err = flow.Resolve(out)
	return out, err
}

// IndependentCandidates 在独立身份校验后保留全部候选，不在多人任务提前指定办理人。
func IndependentCandidates(r flow.Resolution, aliases map[string]string) (flow.Resolution, error) {
	// 人事之外的申请不能借本入口取得回避后的候选。
	if r.BusinessCode != independentBusiness {
		return flow.Resolution{}, flow.ErrInvalid
	}
	// 核准别名表出现空白或非法键即整表不可信。
	if err := independentAliases(aliases); err != nil {
		return flow.Resolution{}, err
	}
	return independentCandidates(r, aliases)
}

// independentCandidates 另建候选切片，只保留双方都与经办、提交不是同一自然人的候选；委托双方同一人也滤去。
func independentCandidates(r flow.Resolution, aliases map[string]string) (flow.Resolution, error) {
	party, err := independentParty(r, aliases)
	if err != nil {
		return flow.Resolution{}, err
	}
	// 入参的候选切片和委托指针都不触碰。
	out := r
	out.Candidates = make([]flow.Candidate, 0, len(r.Candidates))
	for _, c := range r.Candidates {
		keep, err := independentCandidate(c, party, aliases)
		if err != nil {
			return flow.Resolution{}, err
		}
		if keep {
			out.Candidates = append(out.Candidates, c)
		}
	}
	return out, nil
}

// independentParty 把经办和提交的自然人键沿别名链归一到当前键，供逐个候选比对。
func independentParty(r flow.Resolution, aliases map[string]string) ([2]string, error) {
	owner, err := independentKey(r.OwnerKey, aliases)
	if err != nil {
		return [2]string{}, err
	}
	submitter, err := independentKey(r.SubmitterKey, aliases)
	return [2]string{owner, submitter}, err
}

// independentCandidate 判断候选是否保留：委托双方都不能是经办或提交本人，委托双方也不能是同一自然人。
func independentCandidate(c flow.Candidate, party [2]string, aliases map[string]string) (bool, error) {
	principal, err := independentKey(c.Principal.PersonKey, aliases)
	if err != nil {
		return false, err
	}
	assignee, err := independentKey(c.Assignee.PersonKey, aliases)
	if err != nil {
		return false, err
	}
	// 委托双方是同一自然人时，代理只是换一个账号自审。
	if c.Delegation != nil && principal == assignee {
		return false, nil
	}
	return !slices.Contains(party[:], principal) && !slices.Contains(party[:], assignee), nil
}

// independentKey 沿单向别名链找到当前键，未列出的键以原键为准；同一键在链上再次出现即相关环，无法判断身份。
func independentKey(key string, aliases map[string]string) (string, error) {
	seen := make(map[string]bool, len(aliases))
	for {
		// 相关环：继续走下去只会原地打转。
		if seen[key] {
			return "", flow.ErrInvalid
		}
		seen[key] = true
		next, ok := aliases[key]
		// 未列出键以原键为准。
		if !ok {
			return key, nil
		}
		key = next
	}
}

// independentAliases 要求别名表的每个旧键和新键都是合格的稳定键。
func independentAliases(aliases map[string]string) error {
	for old, now := range aliases {
		// 任何一个空白或非法键都会让回避结论不可信。
		if !independentPerson(old) || !independentPerson(now) {
			return flow.ErrInvalid
		}
	}
	return nil
}

// independentPerson 与固定流程对稳定键的要求一致：非空、无前后空白、UTF-8 有效且不超过 64 个字符。
func independentPerson(key string) bool {
	return key != "" && strings.TrimSpace(key) == key && utf8.ValidString(key) && utf8.RuneCountInString(key) <= 64
}
