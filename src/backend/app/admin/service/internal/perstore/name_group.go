// 核对任务的整组摘要绑定当前经办、回避链和候选，供派发、接手与详情共用。
// NAME_SET 是送审复核使用的来源与候选族证据，不能替换 NAME 行的核对任务摘要。
package perstore

import (
	"slices"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// FreezeNameGroup 使用已经生效或即将生效的同一版原单，避免调用方分别拼接绑定和组代。
func FreezeNameGroup(d *ent.HcmPerDocket, rows []Candidate, handlers []string, aliases map[string]string) CandidateSet {
	if d == nil {
		return CandidateSet{}
	}
	chain := slices.Clone(handlers)
	slices.Sort(chain)
	set := CandidateSet{Tenant: d.TenantID, Book: d.BookID, Revision: d.RevisionID, Binding: d.OwnerBindingID, Epoch: d.MatchEpoch,
		Basis: d.BasisDigest, Subject: d.SubjectKey, Handlers: slices.Compact(chain), Rows: rows}
	// 只冻结本组回避所需的身份，不相关人员的归并不改变摘要。
	keys := append([]string{set.Subject}, set.Handlers...)
	for _, r := range rows {
		keys = append(keys, r.Person, r.Owner)
	}
	set.Aliases = NameAliases(keys, aliases)
	return set
}

// NameAliases 沿核准的别名链取到根，已装入的公共后缀不重复扫描。
func NameAliases(keys []string, aliases map[string]string) map[string]string {
	var out map[string]string
	for _, key := range keys {
		for aliases[key] != "" && out[key] == "" {
			if out == nil {
				out = map[string]string{}
			}
			out[key] = aliases[key]
			key = aliases[key]
		}
	}
	return out
}
