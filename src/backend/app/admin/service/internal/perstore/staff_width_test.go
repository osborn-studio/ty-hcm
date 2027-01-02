// 工号固定五位，填错要在提交时就拒绝，不能等到核对。
package perstore

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/roles"
)

// TestStaffNumberWidth 工号是字母加五位数字。内部人员编号不受这条限制。
func TestStaffNumberWidth(t *testing.T) {
	spec := func(subtype string, width int) []byte {
		return fmt.Appendf(nil, `{"schemaVersion":1,"subtype":%q,"companyKey":"co1","bookScope":[1],"orgScope":[4001],"zone":"Asia/Shanghai",
"business":"PER","basis":"B","seriesKey":"no-1","prefix":"CO","width":%d,"start":1,"maxEvidence":"B"}`, subtype, width)
	}
	for _, width := range []int{4, 6} {
		_, err := parsePolicy("NUMBER", spec("STAFF", width))
		require.ErrorIs(t, err, roles.ErrInvalid, "工号 %d 位", width)
	}
	for subtype, width := range map[string]int{"STAFF": 5, "PERSON": 6} {
		_, err := parsePolicy("NUMBER", spec(subtype, width))
		require.NoError(t, err, subtype)
	}
}
