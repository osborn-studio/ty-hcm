// 集成授权冻结真实身份和业务条件，排除预览回滚必然变化的数据库编号。
package allocation

import (
	"testing"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/accountdirectory"
)

// TestEditorSignature 新建账号、成员与绑定编号变化不影响核准，但代次、人员和期限仍受保护。
func TestEditorSignature(t *testing.T) {
	x := operation{}
	x.zone = time.UTC
	x.target = accountdirectory.Row{MembershipID: 10, BindingID: 20, Epoch: 3, PersonKey: "staff"}
	in := &api.AllocationInput{UserId: 4, RoleId: 5, Until: "2027-01-01T12:00:00Z"}
	initial := editorHash(t, x, in)
	// 模拟预览回滚后的新编号。
	in.UserId, x.target.MembershipID, x.target.BindingID = 9, 21, 24
	if editorHash(t, x, in) != initial || in.UserId != 9 {
		t.Fatal("临时编号影响摘要或原始输入")
	}
	assertEditorChanges(t, x, in, initial)
}

// assertEditorChanges 即使新建或首绑，账号失效版本仍须冻结。
func assertEditorChanges(t *testing.T, x operation, in *api.AllocationInput, initial [32]byte) {
	t.Helper()
	x.target.Epoch++
	if editorHash(t, x, in) == initial {
		t.Fatal("账号失效版本变化未被发现")
	}
	x.target.Epoch--
	x.target.PersonKey = "other"
	if editorHash(t, x, in) == initial {
		t.Fatal("人员变化未被发现")
	}
	x.target.PersonKey = "staff"
	// 即使当前是空范围，也不能在确认时换成更晚的截止。
	in.Until = "2027-02-01T12:00:00Z"
	if editorHash(t, x, in) == initial {
		t.Fatal("期限变化未被发现")
	}
}

// editorHash 生成同一签名以检验变更敏感字段。
func editorHash(t *testing.T, x operation, in *api.AllocationInput) [32]byte {
	t.Helper()
	sum, err := x.editorSignature(in, true)
	if err != nil {
		t.Fatal(err)
	}
	return sum
}
