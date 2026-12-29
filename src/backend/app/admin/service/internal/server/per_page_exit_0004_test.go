// 图 34 的离职原因来自确认后的原单，名册按门店逐项授权。
package server_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/per"
)

// exitCatalog4 只给名册经办增加离职原因读权，不允许读离职说明。
func exitCatalog4(items []object) []object {
	rows := dailyCatalog61(formalExitCatalog52(items))
	// 保持所有发起、审批和确认授权不变。
	for _, row := range rows {
		if row["action"] == "handle" {
			row["profile"].(object)["fields"].(object)["exitReason"] = []string{"read"}
		}
	}
	return rows
}

// TestPERPage0004ExitReason 先确认离职，再单独收回门店原因读权。
func TestPERPage0004ExitReason(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: exitCatalog4})
	a := x.prepareExit52(t, x.employ0037(t, formalApplicant0037{}))
	a.grant52(t, x.account, "confirm_exit")
	a.grant52(t, x.maker.User.UserID, "handle")
	a.issue52(t)
	// 未确认时不能提前进入已离职页签。
	checkDaily61(t, x, "EXITED", 0)
	a.confirm51(t)
	x.day = x.today0037()
	item := checkDaily61(t, x, "EXITED", 1)["items"].([]any)[0].(object)
	fields := item["fields"].(object)
	require.Equal(t, "合同到期", fields["exitReason"])
	require.Equal(t, a.last.Format(time.DateOnly), fields["lastDay"])
	require.NotContains(t, fields, "exitExplanation")
	// 同一授权和单据在收权后不出现原因键。
	m := matrixRecord12{4001, "INDEPENDENT", per.InitialFieldMatrix()}
	m.fields["handle"]["exitReason"] = "none"
	m.saveFor(t, x.approvalEnv, a.job.EmployerKey)
	hidden := checkDaily61(t, x, "EXITED", 1)["items"].([]any)[0].(object)
	require.NotContains(t, hidden["fields"], "exitReason")
}
