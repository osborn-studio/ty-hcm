// 账号停用与撤直授不同，原登录凭据也必须作废。
package server_test

import (
	"github.com/stretchr/testify/require"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
)

// TestPER0069Disable 在账号和人员的正式入口间交换停用与批准的顺序。
func TestPER0069Disable(t *testing.T) {
	t.Run("DisableFirst", func(t *testing.T) { disable69(t, false) })
	t.Run("ApprovalFirst", func(t *testing.T) { disable69(t, true) })
}

// disable69 批准先到允许保留已成立的唯一执行，停用先到不能新增执行。
func disable69(t *testing.T, reverse bool) {
	a := approvalSetup(t)
	q := approvalAction(a.submitApproval(t), "APPROVE")
	target := object{"id": a.account}
	stop := confirmInput(t, a.fixture, actionInput(detail(t, a.fixture, target), "DISABLE"))
	calls := [2]act69{post69(t, a.fixture, changePath, stop), change69(t, a.checker, q)}
	got := order69{reverse: reverse, precheck: reverse}.run(t, a.fixture, calls)
	ctx := viewer.NewSystemViewerContext(t.Context())
	count := a.db.Client.HcmExecution.Query().CountX(ctx)
	// 即使批准先完成，随后停用也不能复活旧会话。
	if reverse {
		require.Equal(t, [2]int{200, 200}, got)
		require.Equal(t, 1, count)
		a.checkRace(t)
	} else {
		require.Equal(t, [2]int{200, 403}, got)
		require.Zero(t, count)
	}
	require.Equal(t, "DISABLED", detail(t, a.fixture, target)["status"])
	a.checker.call(t, "me", nil, 401)
	a.checker.call(t, approvalPath+"change", q, 401)
}
