// 核对页逐项对照资料矩阵的查看权限。
package directory

import (
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/per"
	"testing"
)

// TestPERPage0004OpeningBankColumns 即使资料版本上限变化，无权项也不占空位。
func TestPERPage0004OpeningBankColumns(t *testing.T) {
	v := map[string]string{"开户银行": "合成银行", "银行卡号": "000000000001", "工资金额": "111"}
	m := per.InitialFieldMatrix()
	// 不允许将银行与账号合并判断。
	for _, hidden := range []string{"bank.number", "bank.name"} {
		m["handle"][hidden] = "none"
		f := openingColumns(v, m).Fields
		require.NotContains(t, f, "salary")
		require.NotContains(t, f, "bank.number")
		if hidden == "bank.number" {
			require.Equal(t, "合成银行", f["bank.name"])
		} else {
			require.NotContains(t, f, "bank.name")
		}
	}
}
