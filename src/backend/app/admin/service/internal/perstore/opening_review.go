// 启用核对独立于历史采用和入职审批，资格失效不得复用旧核对。
package perstore

import (
	"fmt"
	"slices"

	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
)

// errOpeningChecker 仅待办来源失效时，必须从头另派核对。
var errOpeningChecker = fmt.Errorf("名单核对资格失效: %w", orgfacts.ErrForbidden)

// OpeningReview 已从身份层按原人、别名和代理双方归根，不受当前列表可见范围限制。
type OpeningReview struct {
	Tenant     int64               // 企业
	Person     string              // 被核本人
	Members    []string            // 本人组完整成员
	Candidates []string            // 本次同名候选全集
	Handlers   []string            // 历次经办和接手
	Maker      per.ActionAuthority // 经办当前授权
	Checker    per.ActionAuthority // 独立核对当前授权
	Salary     bool                // 是否涉及调薪内容
}

// Authorize 在送核及正式采用前，分别验证经办和另一位核对者。
func (q OpeningReview) Authorize(areas []per.ActionArea) error {
	if !staffKey(q.Person) || !slices.Contains(q.Members, q.Person) {
		return orgfacts.ErrMissing
	}
	excluded := slices.Concat(q.Members, q.Candidates)
	if !q.Maker.Covers(q.Tenant, "enroll_submit", areas, q.Salary) || !q.Maker.Independent(excluded) {
		return orgfacts.ErrForbidden
	}
	// 代理关系双方及历次经办均不能再作为核对来源。
	excluded = q.exclusions()
	if !q.Checker.Covers(q.Tenant, "enroll_check", areas, q.Salary) || !q.Checker.Independent(excluded) {
		return errOpeningChecker
	}
	return nil
}
