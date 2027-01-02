// 工资组合可以写明多家门店，员工调店时原工资才继续适用。算薪责任仍是每家门店一份。
package perstore

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// dutyRowAt 一家门店的算薪责任。
func dutyRowAt(t *testing.T, id, unit int64) *ent.HcmPerPolicy {
	t.Helper()
	return signedRow(t, fmt.Sprint("duty-", id), id, fmt.Sprintf(`"subtype":"DUTY","orgScope":[%d],"group":"month","payor":"co1","currency":"CNY","operator":"op",
"legal":"co1","declarant":"co1","calendar":"cal","worksite":"W","status":"REGULAR","center":"c","ratio":"1.00000000"`, unit))
}

// payRowAt 一份工资组合，适用门店由用例给出。
func payRowAt(t *testing.T, id int64, units string) *ent.HcmPerPolicy {
	t.Helper()
	return signedRow(t, fmt.Sprint("pay-", id), id, `"subtype":"PAYROLL","group":"month","payor":"co1","unit":"MONTH","currency":"CNY","responsibilityVersion":1,"orgScope":`+units)
}

// payAt 一家门店可选的工资组合编号，没有就是零。
func payAt(unit int64, rows ...*ent.HcmPerPolicy) int64 {
	found := Lookup{Tenant: 1, Book: 1, Day: enableDay}.openingPay(enableDay, rows, payBatch{company: "co1", unit: unit, signers: signedPair})
	if found["month"] == nil {
		return 0
	}
	return found["month"].Payroll.ID
}

// TestPayScopeShared 一份组合写明两家门店，两家都能选。没写到的门店不能选。
func TestPayScopeShared(t *testing.T) {
	rows := []*ent.HcmPerPolicy{dutyRowAt(t, 1, 4001), dutyRowAt(t, 2, 4002), dutyRowAt(t, 3, 4003), payRowAt(t, 9, "[4001,4002]")}
	require.EqualValues(t, 9, payAt(4001, rows...))
	require.EqualValues(t, 9, payAt(4002, rows...))
	require.Zero(t, payAt(4003, rows...))
}

// TestPayScopeSingle 已经按门店各录一份的组合照常有效。
func TestPayScopeSingle(t *testing.T) {
	rows := []*ent.HcmPerPolicy{dutyRowAt(t, 1, 4001), dutyRowAt(t, 2, 4002), payRowAt(t, 8, "[4001]"), payRowAt(t, 9, "[4002]")}
	require.EqualValues(t, 8, payAt(4001, rows...))
	require.EqualValues(t, 9, payAt(4002, rows...))
}

// TestPayScopeTwice 同一家门店同一工资组有两份组合时都不采用，和单笔办理时一致。另一家门店不受影响。
func TestPayScopeTwice(t *testing.T) {
	rows := []*ent.HcmPerPolicy{dutyRowAt(t, 1, 4001), dutyRowAt(t, 2, 4002), payRowAt(t, 8, "[4001]"), payRowAt(t, 9, "[4001,4002]")}
	require.Zero(t, payAt(4001, rows...))
	require.EqualValues(t, 9, payAt(4002, rows...))
}
