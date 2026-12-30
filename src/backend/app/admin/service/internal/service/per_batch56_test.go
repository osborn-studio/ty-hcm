// 事项 56 本人端识别提示与实际到岗事实。
package service

import (
	kerr "github.com/go-kratos/kratos/v2/errors"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/per"
	"testing"
)

// TestPER56SelfHolder 持卡人从姓名派生，不能指望员工填写同名字段。
func TestPER56SelfHolder(t *testing.T) {
	require.Equal(t, "卡上没有姓名", hintLabel(per.Unprinted))
}

// TestPER56SelfArrival 同为取消，只有确实登记报到的单据可显示未办成。
func TestPER56SelfArrival(t *testing.T) {
	for _, stage := range []string{"ARRIVAL", "CANCELLED", "TERMINATED"} {
		v := SelfView{Stage: stage}
		require.NoError(t, v.status(EntryFacts{ArrivalState: "REPORT"}))
		require.Contains(t, v.Message, "已报到")
		if stage != "ARRIVAL" {
			require.Contains(t, v.Message, "未办成")
		}
	}
	// 未登记不得暗示已报到。
	v := SelfView{Stage: "CANCELLED"}
	require.NoError(t, v.status(EntryFacts{}))
	require.NotContains(t, v.Message, "已报到")
}

// TestPER56Position 岗位冲突只给出业务原因，通用并发冲突仍单独提示。
func TestPER56Position(t *testing.T) {
	blocked := kerr.FromError(dirFailure(directory.ErrPersonnelInUse))
	require.EqualValues(t, 409, blocked.Code)
	require.Equal(t, "DIRECTORY_PERSONNEL_IN_USE", blocked.Reason)
	require.Contains(t, blocked.Message, "人事单据")
	require.Equal(t, "DIRECTORY_CONFLICT", kerr.FromError(dirFailure(directory.ErrConflict)).Reason)
}
