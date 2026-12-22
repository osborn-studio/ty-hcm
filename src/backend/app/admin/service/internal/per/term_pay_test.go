// 待遇核准凭据与调薪交接权限相互独立。
package per

import (
	"errors"
	"go-wind-admin/app/admin/service/internal/roles"
	"strings"
	"testing"
)

// TestPERTermsPay 只有独立授权才可交接，正式待遇还要核准版本。
func TestPERTermsPay(t *testing.T) {
	p := PayTransfer{Instruction: "pay-task.1"}
	if _, err := p.Resolve(); !errors.Is(err, roles.ErrForbidden) {
		t.Fatal("未授权可调薪")
	}
	p.Authorized = true
	if got, err := p.Resolve(); got != "" || err != nil {
		t.Fatal("缺正式批准应只交接")
	}
	// 未核准不能夹带正式版本。
	p.Basis = "basis.2"
	if _, err := p.Resolve(); !errors.Is(err, roles.ErrInvalid) {
		t.Fatal("未经批准的版本")
	}
	checkApprovedPay(t, p)
}

// checkApprovedPay 正式版本及依据成对登记。
func checkApprovedPay(t *testing.T, p PayTransfer) {
	t.Helper()
	p.Approved = true
	if _, err := p.Resolve(); !errors.Is(err, roles.ErrInvalid) {
		t.Fatal("缺少核准依据")
	}
	p.Proof = "approval_3"
	if got, err := p.Resolve(); got != p.Basis || err != nil {
		t.Fatal("有效批准无法采用")
	}
	// 有批准号仍须独立授权。
	p.Authorized = false
	if _, err := p.Resolve(); !errors.Is(err, roles.ErrForbidden) {
		t.Fatal("正式批准替代独立权限")
	}
}

// TestPERTermsRefs 空白、占位符以及伪造的金额表达式不得作为正式引用。
func TestPERTermsRefs(t *testing.T) {
	for _, bad := range []string{"", "  ", "***", "-", "..", "null", "N/A", "=A1", "pay 1", "薪资", "v:2", strings.Repeat("v", 65)} {
		for _, q := range []PayTransfer{{true, true, bad, "proof", "value"}, {true, true, "task", bad, "value"}, {true, true, "task", "proof", bad}} {
			if got, err := q.Resolve(); got != "" || !errors.Is(err, roles.ErrInvalid) {
				t.Fatal("未拒绝错误的受控引用")
			}
		}
	}
}
