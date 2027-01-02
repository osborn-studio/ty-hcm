// 受阻明细对外只给锁的业务和本次涉及的日期，核准凭据和内部编号留在后端。
package directory

import (
	"encoding/json"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"

	"github.com/stretchr/testify/require"
)

// lockDay 虚构业务日，按数据库日期列的零点保存。
func lockDay(t *testing.T, day string) *time.Time {
	t.Helper()
	at, err := time.Parse(time.DateOnly, day)
	require.NoError(t, err)
	return &at
}

// TestPERPage0005LockBasis 止日为空、只锁一天和早于本次改写的锁，都按本次涉及的日期给出。
func TestPERPage0005LockBasis(t *testing.T) {
	from := lockDay(t, "2026-12-24")
	// 起点早于本次改写的锁只从改写首日算起，止日不含当天。
	rows := []*ent.HcmPerPeriodLock{
		{ID: 71, BusinessCode: "ENTRY", CompanyKey: "co1", ProofKey: "proof-secret", PolicyID: 9, ValidFrom: *from, ValidUntil: lockDay(t, "2026-12-25")},
		{ID: 72, BusinessCode: "HCM_PER", CompanyKey: "co1", ProofKey: "proof-secret", PolicyID: 9, ValidFrom: *lockDay(t, "2026-12-01")},
	}
	// 键与受阻证据的真实写法一致，入职没有改写止日。
	var open *time.Time
	raw, err := json.Marshal(map[string]any{"issue": "PER_PERIOD_LOCK", "state": "BLOCKED", "from": *from, "until": open,
		"companies": []string{"co1"}, "locks": rows, "cancelled": false, "input": "digest-secret", "last": 3})
	require.NoError(t, err)
	out, err := arrivalLockBasis(raw)
	require.NoError(t, err)
	// 对外只有日期和业务，不带凭据、配置编号和摘要。
	require.JSONEq(t, `{"issue":"PER_PERIOD_LOCK","state":"BLOCKED","from":"2026-12-24","companies":["co1"],"cancelled":false,
		"locks":[{"business":"ENTRY","from":"2026-12-24","until":"2026-12-25"},{"business":"HCM_PER","from":"2026-12-24"}]}`, out)
}

// TestPERPage0005LockBasisEnd 本次改写有止日时，锁期不超出改写范围，读不懂的证据仍拒绝。
func TestPERPage0005LockBasisEnd(t *testing.T) {
	rows := []*ent.HcmPerPeriodLock{{BusinessCode: "ENTRY", ValidFrom: *lockDay(t, "2026-12-25")}}
	raw, err := json.Marshal(map[string]any{"from": lockDay(t, "2026-12-24"), "until": lockDay(t, "2026-12-27"), "locks": rows})
	require.NoError(t, err)
	out, err := arrivalLockBasis(raw)
	require.NoError(t, err)
	require.JSONEq(t, `{"from":"2026-12-24","until":"2026-12-27","locks":[{"business":"ENTRY","from":"2026-12-25","until":"2026-12-27"}]}`, out)
	// 读不懂时不能当作没有锁。
	_, err = arrivalLockBasis([]byte("不是证据"))
	require.ErrorIs(t, err, ErrConflict)
}
