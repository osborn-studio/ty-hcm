// 启用日期每家公司一个，一份规则可以写明多家门店。
package perstore

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// enableDay 各用例共同的启用日。
var enableDay = time.Date(2028, 1, 3, 0, 0, 0, 0, time.UTC)

// enableRow 一份已由两人核对的启用日期规则，只有适用门店不同。
func enableRow(t *testing.T, id int64, units string) *ent.HcmPerPolicy {
	t.Helper()
	body, err := normalizedSpec(fmt.Appendf(nil, `{"schemaVersion":1,"subtype":"ENABLE","companyKey":"co1","bookScope":[1],"orgScope":%s,
"zone":"Asia/Shanghai","business":"PER","basis":"B","employerKey":"co1","enabledFrom":"2028-01-03"}`, units))
	require.NoError(t, err)
	maker, checker := int64(11), int64(12)
	return &ent.HcmPerPolicy{ID: id, TenantID: 1, Kind: "APPROVAL", PolicyKey: fmt.Sprint("go-live-", id), RevisionNo: 1, State: "CONFIRMED",
		ValidFrom: enableDay, Spec: body, Digest: digest(body), ApprovalRef: "proof", MakerBindingID: &maker, CheckerBindingID: &checker, DecisionAt: &enableDay}
}

// enabledAt 查一家门店能用的启用日期。准备人和核对人是两个人。
func enabledAt(unit int64, rows ...*ent.HcmPerPolicy) map[string]OpeningOptions {
	people := map[int64]*ent.HcmPersonBinding{11: {UserID: 1, PersonKey: "maker"}, 12: {UserID: 2, PersonKey: "checker"}}
	return Lookup{Tenant: 1, Book: 1, Day: enableDay}.openingDays(rows, payBatch{unit: unit, signers: people})
}

// TestOpeningDayShared 一份规则写明两家门店，两家都能用，没写到的门店不能用。
func TestOpeningDayShared(t *testing.T) {
	row := enableRow(t, 31, "[4001,4002]")
	for _, unit := range []int64{4001, 4002} {
		require.Equal(t, enableDay, enabledAt(unit, row)["co1"].Day, "门店 %d", unit)
	}
	require.Empty(t, enabledAt(4003, row))
}

// TestOpeningDaySingle 已经按门店各录一份的规则照常有效。
func TestOpeningDaySingle(t *testing.T) {
	rows := []*ent.HcmPerPolicy{enableRow(t, 31, "[4001]"), enableRow(t, 32, "[4002]")}
	require.EqualValues(t, 31, enabledAt(4001, rows...)["co1"].Policy)
	require.EqualValues(t, 32, enabledAt(4002, rows...)["co1"].Policy)
}

// TestOpeningDayTwice 新旧两份规则写到同一家门店时都不采用，不默选一份，顺序不影响结果。另一家门店不受影响。
func TestOpeningDayTwice(t *testing.T) {
	both, one := enableRow(t, 31, "[4001,4002]"), enableRow(t, 32, "[4001]")
	require.Empty(t, enabledAt(4001, both, one))
	require.Empty(t, enabledAt(4001, one, both))
	require.EqualValues(t, 31, enabledAt(4002, both, one)["co1"].Policy)
}
