// 受锁说明必须对应真实锁期，不能只凭原日与实到日不同就改变说法。
package directory

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// TestPERPageEntryLock 计划后天、今天报到。锁到今天才叫实际到岗日被锁，只锁明天是变动期间被锁。
func TestPERPageEntryLock(t *testing.T) {
	day := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	plan := day.AddDate(0, 0, 2)
	span := func(from, until string) string {
		return `[{"code":"PER_PERIOD_LOCK","from":"` + from + `","until":"` + until + `"}]`
	}
	cases := []struct {
		name, blocks, amended, kind, reason string // 场景、查验留存、已落实的改期日及应有说明
	}{
		{"实到日被锁", span("2027-01-01", "2027-01-02"), "", "ARRIVAL_LOCK", "实际到岗日所在期间已锁定"},
		{"整段被锁", span("2027-01-01", "2027-01-03"), "", "ARRIVAL_LOCK", "实际到岗日所在期间已锁定"},
		{"只锁中间一天", span("2027-01-02", "2027-01-03"), "", "CHANGE_LOCK", "改期涉及的期间已锁定"},
		{"没有锁期依据", "[]", "", "CHANGE_LOCK", "改期涉及的期间已锁定"},
		// 改期已落实到今天，按新安排报到不涉及变动期间。
		{"按改后日期报到", "[]", "2027-01-01", "ARRIVAL_LOCK", "实际到岗日所在期间已锁定"},
	}
	for _, v := range cases {
		t.Run(v.name, func(t *testing.T) {
			p := pageTicket{doc: &ent.HcmPerDocket{Kind: "ENTRY", EffectiveOn: &plan}, item: &api.WorkItem{Issue: "PER_PERIOD_LOCK", Execution: "BLOCKED"},
				t: &approvalTicket{ticket: &ticket{}, entryPlanDay: v.amended}}
			p.arrivalFacts([]*ent.HcmPerArrival{{Kind: "REPORT", ActualDay: &day}})
			require.NoError(t, p.readLock([]byte(v.blocks)))
			kind, reason := p.blockedKind()
			require.Equal(t, v.kind, kind)
			require.Contains(t, reason, v.reason)
		})
	}
}

// TestPERPageEntryLockKept 解锁后的补充查验没有命中锁，不能抹掉原受阻说明。
func TestPERPageEntryLockKept(t *testing.T) {
	p := pageTicket{}
	require.NoError(t, p.readLock([]byte(`[{"from":"2027-01-01","until":"2027-01-02"}]`)))
	require.NoError(t, p.readLock([]byte(`[]`)))
	require.Equal(t, []lockedSpan{{From: "2027-01-01", Until: "2027-01-02"}}, p.lockedDays)
	// 读不懂的记录按冲突处理，不猜测锁期。
	require.ErrorIs(t, p.readLock([]byte(`{`)), ErrConflict)
}
