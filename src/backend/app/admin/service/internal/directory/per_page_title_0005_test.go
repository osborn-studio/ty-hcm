// 关联单标题必须说明与原业务的差别。
package directory

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// TestPERPage0005LinkedTitles 关联动作不能沿用原离职或支援标题。
func TestPERPage0005LinkedTitles(t *testing.T) {
	a := &approvalTicket{}
	a.body.Term = &perstore.TermProof{Axis: "EXIT"}
	require.Equal(t, "员工离职", a.personnelTitle())
	for action, want := range map[string]string{"RESCHEDULE_EXIT": "改离职日期", "CANCEL_EXIT": "取消离职", "RESTORE_EXIT": "离职日期延后"} {
		a.body.ExitLink = &exitLink{Action: action}
		require.Equal(t, want, a.personnelTitle())
	}
	// 延后和撤销共用更正方法，审批人需在点开原单前看清目的。
	a.body.ExitLink = &exitLink{Action: "RESTORE_EXIT", Revoke: true}
	require.Equal(t, "撤销离职", a.personnelTitle())
	a.body.ExitLink = nil
	a.body.Term.Axis = "END_SUPPORT"
	require.Equal(t, "支援提前结束", a.personnelTitle())
}

// TestPERPage0005SplitTitle 同一类双档单据按冻结的合拆方向区分。
func TestPERPage0005SplitTitle(t *testing.T) {
	a := &approvalTicket{}
	a.body.Pair = &recordBasis{}
	a.body.Term = &perstore.TermProof{Axis: "RESOLUTION", Value: "SPLIT"}
	require.Equal(t, "撤销误合并", a.personnelTitle())
	a.body.Term.Value = "MERGE"
	require.Equal(t, "合并档案", a.personnelTitle())
}
