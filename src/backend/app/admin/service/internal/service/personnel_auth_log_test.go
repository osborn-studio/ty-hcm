// 人事审批沿用原平台身份错误分类，禁止复用会打印参数堆栈的故障出口。
package service

import (
	"bytes"
	"errors"
	"log"
	"testing"

	kerr "github.com/go-kratos/kratos/v2/errors"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/roles"
)

// TestPER0002WorkflowAuth 依赖异常与业务拒绝均保留旧原因码。
func TestPER0002WorkflowAuth(t *testing.T) {
	var buf bytes.Buffer
	old := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(old)
	// 用与原平台完全相同的拒绝类别核对兼容性。
	causes := map[error]string{identity.ErrUnauthenticated: "SESSION_INVALID", roles.ErrForbidden: "ROLE_FORBIDDEN", roles.ErrPresets: "ROLE_PRESETS_REVIEW", errors.New("synthetic-driver"): "PLAT_UNAVAILABLE"}
	for cause, want := range causes {
		got := kerr.FromError(workflowFailure("PER", cause))
		if got.Reason != want || buf.Len() != 0 {
			t.Fatal("审批身份错误变更或绕过收口")
		}
	}
}
