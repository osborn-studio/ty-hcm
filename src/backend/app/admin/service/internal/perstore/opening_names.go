// 同名核对只消费已经核权的证据引用，不能在启用流程中要求恢复早期照片。
package perstore

import (
	"slices"

	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
)

// OpeningCandidate 以原号区分已合并到同一根的不同候选。
type OpeningCandidate struct {
	Key     string // 候选原号
	Root    string // 当前根
	Version int64  // 人员版
	Photo   string // 核实后的原件状态
}

// OpeningProof 仅从本修订仍有效的独立核对结果载入。
type OpeningProof struct {
	Candidate OpeningCandidate // 核对时的候选
	Epoch     int64            // 组代
	Set       string           // 当时的全集摘要
	Verdict   string           // 明确的异人结论
	Evidence  int64            // 已核同修订的证据号
	Reviewer  string           // 实际核对人根
	Principal string           // 被代理人根
	Qualified bool             // 此来源仍有权核对该候选
	Viewed    bool             // 已获权核看有效原件
	Alternate bool             // 已按缺图来源、本人新证、标记、原册、经历逐一核清
}

// OpeningNames 来自最新身份核实与本次整组旧结论的批量比对。
type OpeningNames struct {
	Epoch    int64              // 当前组代
	Set      string             // 绑定候选、身份和权限版本的最新集合摘要
	Expected []OpeningCandidate // 企业内全集
	Proofs   []OpeningProof     // 逐人结论
}

// CheckNames 禁止单候选证明代替整组，也不能用同一人的两份结论补行数。
func (q OpeningReview) CheckNames(n OpeningNames) error {
	if n.Epoch < 1 || n.Set == "" || len(n.Proofs) != len(n.Expected) {
		return orgfacts.ErrMissing
	}
	expected, err := q.expectedNames(n.Expected)
	if err != nil {
		return err
	}
	// 不要求指定的名单核对人包办所有同名核对。
	excluded := q.exclusions()
	for _, p := range n.Proofs {
		candidate, ok := expected[p.Candidate.Key]
		if !ok || candidate != p.Candidate || p.Epoch != n.Epoch || p.Set != n.Set || !p.accepted(excluded) {
			return orgfacts.ErrConflict
		}
		delete(expected, p.Candidate.Key)
	}
	return nil
}

// expectedNames 逐一核对回避名单和实际候选人根。
func (q OpeningReview) expectedNames(rows []OpeningCandidate) (map[string]OpeningCandidate, error) {
	byKey, roots := make(map[string]OpeningCandidate, len(rows)), make(map[string]bool)
	for _, v := range rows {
		if !staffKey(v.Key) || !staffKey(v.Root) || v.Version < 1 || byKey[v.Key].Key != "" || v.Root == q.Person {
			return nil, orgfacts.ErrConflict
		}
		byKey[v.Key], roots[v.Root] = v, true
	}
	// 允许多个别号归到同一根，不得少回避任何一人。
	for _, root := range q.Candidates {
		if !roots[root] {
			return nil, orgfacts.ErrConflict
		}
		delete(roots, root)
	}
	if len(roots) > 0 {
		return nil, orgfacts.ErrMissing
	}
	return byKey, nil
}

// exclusions 代理双方和曾经接手的人均不得核本组。
func (q OpeningReview) exclusions() []string {
	all := slices.Concat(q.Members, q.Candidates, q.Handlers)
	return append(all, q.Maker.Root, q.Maker.Principal)
}

// accepted 对每个旧档单独区分可看、确无和待核，待核不得改用替代件。
func (p OpeningProof) accepted(excluded []string) bool {
	a := per.ActionAuthority{Root: p.Reviewer, Principal: p.Principal}
	if p.Evidence < 1 || !p.Qualified || !a.Independent(excluded) || p.Verdict != "DISTINCT" {
		return false
	}
	switch p.Candidate.Photo {
	case "AVAILABLE":
		return p.Viewed
	case "CLEARED", "PURGED", "NEVER":
		return p.Alternate
	default:
		return false
	}
}
