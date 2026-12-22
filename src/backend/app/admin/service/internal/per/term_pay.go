// 待遇只登记受控版本，不接收工资数额。
package per

import (
	"go-wind-admin/app/admin/service/internal/roles"
	"regexp"
)

// PayTransfer 独立转交权限与正式批准分别来自当前授权和已验原件。
type PayTransfer struct {
	Authorized, Approved      bool   // 发起授权和正式待遇核准
	Instruction, Proof, Basis string // 交接号、凭据及版本引用
}

// payReference 只接受可回查的文本标识。
var payReference = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$")

// TermReference 校验受控标识，既有编号规则拒绝科学计数法。
func TermReference(key string) bool {
	value, err := BusinessKey(key)
	return err == nil && value == key && payReference.MatchString(key) && !isPlaceholderNote(key)
}

// Resolve 只有独立核准后方可使用正式引用，否则仅建立交接。
func (p PayTransfer) Resolve() (string, error) {
	if !p.Authorized {
		return "", roles.ErrForbidden
	}
	if !TermReference(p.Instruction) {
		return "", roles.ErrInvalid
	}
	if !p.Approved {
		if p.Proof != "" || p.Basis != "" {
			return "", roles.ErrInvalid
		}
		return "", nil
	}
	// 原批准缺一项也不能采用。
	if !TermReference(p.Proof) || !TermReference(p.Basis) {
		return "", roles.ErrInvalid
	}
	return p.Basis, nil
}
