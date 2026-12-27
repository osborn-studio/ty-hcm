// 新人确认以企业登记号串行核对真实尝试、当前业务组和已经提交的原命令。
package perstore

import (
	"slices"

	"go-wind-admin/app/admin/service/internal/roles"
)

// HireAction 换序、跨批回查以原尝试验证原回执，内容不同只指向原单。
func (a ImportAttempt) HireAction(u ImportGroup, r ImportReceipt) (string, error) {
	if !a.sameHire(u) {
		return "", roles.ErrConflict
	}
	if r.State == "UNKNOWN" || r.State == "" {
		return "VERIFY", nil
	}
	if r.State == "VERIFIED_EMPTY" {
		return a.issueAction(u, r)
	}
	// 原回执必须能回指真实 DRAFT，不能用名单核对凭据代替。
	if err := a.Match(r); err != nil {
		return "", err
	}
	if u.Digest != r.Ref.Digest || u.Book != r.Ref.Book {
		return "ORIGINAL", nil
	}
	return r.State, nil
}

// issueAction 只有查明本次没有任何提交、路由与原件逐项相同，才可以调用正式事务。
func (a ImportAttempt) issueAction(u ImportGroup, r ImportReceipt) (string, error) {
	if r.Ref != a.Ref || r.Case != 0 || r.Revision != 0 || len(r.Lines) != 0 {
		return "", roles.ErrConflict
	}
	if u.Digest != a.Ref.Digest || u.Book != a.Ref.Book || u.Prior != a.Unit.Prior || !slices.Equal(u.Lines, a.Unit.Lines) {
		return "", roles.ErrConflict
	}
	return "ISSUE", nil
}

// sameHire 新人一人一行，原登记同时也是本行的唯一业务键。
func (a ImportAttempt) sameHire(u ImportGroup) bool {
	if !a.valid() || !a.Unit.Hire || !u.Hire || u.Tenant != a.Ref.Tenant || u.Key != a.Ref.Key || len(u.Lines) != 1 {
		return false
	}
	return a.Unit.Lines[0].Origin == a.Ref.Key && u.Lines[0].Origin == u.Key
}
