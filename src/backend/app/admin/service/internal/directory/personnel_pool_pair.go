// 委托不改变双方的资料用途。每条行独立判断完整性，来源绑定实际使用的两份授权。
package directory

import (
	"cmp"
	"fmt"
	"slices"

	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// poolGrant 持有独立通过本步的动作授权，原件资格只取该行。
type poolGrant struct {
	row      scopeproof.Row // 本人的独立授权行。
	original bool           // 同一行能够查看全部必看资料。
}

// grantPair 首行为实际人，委托时第二行为应办人。
type grantPair [2]poolGrant

// canView 任何一方缺失完整原件权均不能批准入职。
func (p grantPair) canView() bool {
	return p[0].original && p[1].original
}

// grantReference 角色行同时指明分配编号，不能用相同角色的其他分配重放。
func grantReference(r scopeproof.Row) string {
	if r.AssignmentID > 0 {
		return fmt.Sprintf("%s:assignment:%d", poolSourceKey(r), r.AssignmentID)
	}
	return poolSourceKey(r)
}

// references 分派记录不写个人资料，只保留受托与委托授权编号。
func (p grantPair) references() [2]string {
	return [2]string{grantReference(p[0].row), grantReference(p[1].row)}
}

// compareGrants 以原件编号和分配号稳定排序，同一来源有多段时再按整行摘要区分。
func compareGrants(a, b poolGrant) int {
	if v := cmp.Compare(grantReference(a.row), grantReference(b.row)); v != 0 {
		return v
	}
	return cmp.Compare(orgDigest(a.row), orgDigest(b.row))
}

// delegatedPair 优先选择首对双方都能完整查看的来源，否则只保留动作来源供退回或普通步骤使用。
func delegatedPair(actual, principal []poolGrant) (grantPair, bool) {
	if len(actual) == 0 || len(principal) == 0 {
		return grantPair{}, false
	}
	slices.SortFunc(actual, compareGrants)
	slices.SortFunc(principal, compareGrants)
	for _, a := range actual {
		for _, b := range principal {
			pair := grantPair{a, b}
			if pair.canView() {
				return pair, true
			}
		}
	}
	return grantPair{actual[0], principal[0]}, true
}

// grantPairs 直接授权分别入池，一份委托按其编号和版本只记一对有效来源。
func (t *approvalTicket) grantPairs(n flow.Node, c flow.Candidate) []grantPair {
	rows := t.originalGrants(c.Assignee, n)
	if c.Delegation != nil {
		if pair, ok := delegatedPair(rows, t.originalGrants(c.Principal, n)); ok {
			return []grantPair{pair}
		}
		return nil
	}
	out := make([]grantPair, 0, len(rows))
	for _, r := range rows {
		out = append(out, grantPair{r})
	}
	return out
}

// delegationPairs 原始任务与已办记录均保留实际选择的两行，单条直接授权仍由池行记录。
func delegationPairs(rows []poolAssignment) map[string][2]string {
	pairs := map[string][2]string{}
	for _, r := range rows {
		if r.Pair != nil {
			pairs[r.Key] = *r.Pair
		}
	}
	return pairs
}
