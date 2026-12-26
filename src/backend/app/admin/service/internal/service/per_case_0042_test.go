// 以二月二十四日到店、二十五日补报、二十六日原计划检验锁期的先后与范围。
package service

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// arrivalEarly 保存的实到和亲验已分别提交，锁覆盖二十四日。
func arrivalEarly() (ArrivalCase, ArrivalGrant, ArrivalDates) {
	v, g, _ := arrivalSample()
	v.Now = v.Now.AddDate(0, 0, -1)
	v.Fact.Actual, v.Fact.ReportedAt = "2028-02-24", v.Now
	v.Inspection.Actual, v.Inspection.At = v.Fact.Actual, v.Now.Add(-time.Minute)
	lock := ArrivalLock{Tenant: 1, Book: 2, Company: "A", Business: "PER_ENTRY", First: v.Fact.Actual, Last: v.Fact.Actual, ID: 43, Edition: 2,
		Effective: v.Now.Add(-time.Hour), Proof: 93, State: "ACTIVE"}
	d := ArrivalDates{Key: v.Key, Expected: v.Version, Day: v.Fact.Actual, Known: true, Locks: []ArrivalLock{lock}, Vacancy: allDaysFree}
	return v, g, d
}

// allDaysFree 本次增占期间有足够编制，仅查询。
func allDaysFree(ArrivalKey, orgfacts.Period) ([]string, bool) { return nil, true }

// TestPER0042Locked 不移动日期、不生成申请、不增占，保留受影响交集和查验依据。
func TestPER0042Locked(t *testing.T) {
	v, g, d := arrivalEarly()
	original := v
	got := d.AfterReport(v, g)
	require.Equal(t, "BLOCKED", got.Action)
	require.Empty(t, got.Extra)
	require.Len(t, got.Hits, 1)
	require.Equal(t, d.Locks[0], got.Hits[0].Basis)
	require.Equal(t, orgfacts.Period{From: "2028-02-24", Until: "2028-02-25"}, got.Hits[0].Overlap)
	// 三个时间分别由原事实取，补报不能更改实到日。
	require.Equal(t, original, v)
	require.Equal(t, "2028-02-24", v.Fact.Actual)
	require.True(t, v.Inspection.At.Before(v.Fact.ReportedAt))
	d.Day = v.Key.Day
	require.Equal(t, "DENY", d.AfterReport(v, g).Action)
}

// TestPER0042Other 公司、账套、业务或交集以外的锁不能误伤，未来生效同理。
func TestPER0042Other(t *testing.T) {
	for _, edit := range []func(*ArrivalLock){
		func(l *ArrivalLock) { l.Company = "B" }, func(l *ArrivalLock) { l.Tenant++ }, func(l *ArrivalLock) { l.Book++ },
		func(l *ArrivalLock) { l.Business = "PER_TERM" }, func(l *ArrivalLock) { l.Effective = l.Effective.Add(time.Hour + time.Second) },
		func(l *ArrivalLock) { l.First, l.Last = "2028-02-26", "2028-02-28" },
	} {
		v, g, d := arrivalEarly()
		edit(&d.Locks[0])
		got := d.AfterReport(v, g)
		require.Equal(t, "REVIEW", got.Action)
		require.Empty(t, got.Hits)
		require.Equal(t, orgfacts.Period{From: "2028-02-24", Until: "2028-02-26"}, got.Extra)
	}
}

// TestPER0042Delayed 推迟到闰日时要核中间改写日及实到日，不能只看端点。
func TestPER0042Delayed(t *testing.T) {
	v, g, d := arrivalEarly()
	v.Now = v.Now.AddDate(0, 0, 4)
	v.Fact.Actual, v.Fact.ReportedAt = "2028-02-29", v.Now
	v.Inspection.Actual, v.Inspection.At = v.Fact.Actual, v.Now
	d.Day, d.Vacancy = v.Fact.Actual, nil
	for _, day := range []string{"2028-02-26", "2028-02-27", "2028-02-29"} {
		d.Locks[0].First, d.Locks[0].Last = day, day
		got := d.AfterReport(v, g)
		require.Equal(t, "BLOCKED", got.Action)
		require.Empty(t, got.Extra)
	}
	// 晚到不增加期间，解除后也要独立审批。
	d.Locks = nil
	require.Equal(t, "REVIEW", d.AfterReport(v, g).Action)
}

// TestPER0042Pending 待核或更正中的依据不能视为已锁死，核准后仍须重新亲验。
func TestPER0042Pending(t *testing.T) {
	v, g, d := arrivalEarly()
	v.Execution, v.Review.Stage = "BLOCKED", "DATE_BLOCKED"
	for _, stage := range []string{"CHECKING", "CORRECTING"} {
		d.Locks[0].State = stage
		require.Equal(t, "WAIT_LOCK", d.AfterReport(v, g).Action)
	}
	d.Locks = nil
	require.Equal(t, "REINSPECT", d.AfterReport(v, g).Action)
	v.Execution, v.Review.Stage = "READY", "PENDING_ARRIVAL"
	v.Inspection.Current = false
	require.Equal(t, "REINSPECT", d.AfterReport(v, g).Action)
	// 原人失权后由有权人另验，不能复用原人的签名。
	g.Role, g.Actor = "STORE", arrivalActor()
	v.Inspection.Current = true
	require.Equal(t, "REINSPECT", d.AfterReport(v, g).Action)
	v.Inspection.ID++
	v.Inspection.By = g.Actor.Stamp()
	require.Equal(t, "REVIEW", d.AfterReport(v, g).Action)
}

// TestPER0042OneFull 二十五日缺额则二十四日也不能先占，所有未决原因均需保留。
func TestPER0042OneFull(t *testing.T) {
	v, g, d := arrivalEarly()
	d.Vacancy = func(k ArrivalKey, p orgfacts.Period) ([]string, bool) {
		require.Equal(t, v.Key, k)
		require.Equal(t, orgfacts.Period{From: "2028-02-24", Until: "2028-02-26"}, p)
		return []string{"2028-02-25"}, true
	}
	got := d.AfterReport(v, g)
	require.Equal(t, "BLOCKED", got.Action)
	require.Equal(t, []string{"2028-02-25"}, got.Missing)
	require.Empty(t, got.Extra)
	// 锁已解除，缺额不能再按锁终止。
	d.Locks = nil
	got = d.AfterReport(v, g)
	require.Equal(t, "WAIT_SEATS", got.Action)
	require.Empty(t, got.Hits)
	require.Empty(t, got.Extra)
}

// TestPER0042Order 已有冲突批准先拦启锁，仅有原计划且不交叠不拦。
func TestPER0042Order(t *testing.T) {
	v, g, d := arrivalEarly()
	l := d.Locks[0]
	require.Equal(t, "CLEAR", l.BeforeActivation(v, ""))
	v.Change = "APPROVING"
	require.Equal(t, "CLEAR", l.BeforeActivation(v, d.Day))
	require.Equal(t, "RETURN_FIRST", d.AfterReport(v, g).Action)
	v.Change = "APPROVED"
	require.Equal(t, "REJECT", l.BeforeActivation(v, d.Day))
	require.Equal(t, "CHECK_RESULTS", d.AfterReport(v, g).Action)
	// 即使没有改期，原批准开始后的日期也要保护。
	v.Change = "NONE"
	l.First, l.Last = v.Key.Day, v.Key.Day
	require.Equal(t, "REJECT", l.BeforeActivation(v, ""))
	v.Execution = "UNKNOWN"
	require.Equal(t, "QUERY", l.BeforeActivation(v, ""))
}

// TestPER0042Stale 依据不全、换代或冒用日期不得送审。
func TestPER0042Stale(t *testing.T) {
	for _, edit := range []func(*ArrivalDates){
		func(d *ArrivalDates) { d.Expected++ }, func(d *ArrivalDates) { d.Key.Generation++ }, func(d *ArrivalDates) { d.Day = "2028-02-23" },
		func(d *ArrivalDates) { d.Known = false }, func(d *ArrivalDates) { d.Locks[0].Edition = 0 }, func(d *ArrivalDates) { d.Locks[0].Proof = 0 },
		func(d *ArrivalDates) { d.Locks[0].First = "2028-02-31" }, func(d *ArrivalDates) { d.Locks[0].Last = "" }, func(d *ArrivalDates) { d.Locks[0].State = "" },
	} {
		v, g, d := arrivalEarly()
		edit(&d)
		got := d.AfterReport(v, g)
		require.NotEqual(t, "BLOCKED", got.Action)
		require.NotEqual(t, "REVIEW", got.Action)
		require.Empty(t, got.Extra)
	}
}

// TestPER0042Message 口头消息须先核来源，不能由仅有经办资格者填日期。
func TestPER0042Message(t *testing.T) {
	v, g, d := arrivalEarly()
	g.Actor.Arrival = false
	require.Equal(t, "DENY", d.AfterReport(v, g).Action)
	v.Fact = ArrivalFact{State: "MESSAGE", Source: 5}
	v.Inspection = ArrivalInspection{}
	d.Day = ""
	require.Equal(t, "VERIFY_SOURCE", d.AfterReport(v, g).Action)
	v.Fact.Source = 0
	require.Equal(t, "DENY", d.AfterReport(v, g).Action)
}

// TestPER0042Current 未查清在途结果前，即便原授权依据正在重核也不可转作确认。
func TestPER0042Current(t *testing.T) {
	v, g, d := arrivalEarly()
	v.Execution, v.Approved = "CHECKING", false
	require.Equal(t, "QUERY", d.Locks[0].BeforeActivation(v, ""))
	require.Equal(t, "CHECK_RESULTS", d.AfterReport(v, g).Action)
	v.Execution, v.Approved = "READY", true
	d.Locks = nil
	v.Review.ArrivalIssue = true
	require.Equal(t, "DENY", d.AfterReport(v, g).Action)
	v.Review.ArrivalIssue, v.Review.DuplicateClear = false, false
	require.Equal(t, "DENY", d.AfterReport(v, g).Action)
	v.Review.DuplicateClear = true
	d.Vacancy = nil
	require.Equal(t, "WAIT_SEATS", d.AfterReport(v, g).Action)
}

// TestPER0042AllLocks 分段锁定保留全部交集，有待核的不能据以终止。
func TestPER0042AllLocks(t *testing.T) {
	v, g, d := arrivalEarly()
	l := d.Locks[0]
	l.ID, l.First, l.Last = 44, "2028-02-25", "2028-02-27"
	l.Effective = v.Now
	d.Locks = append(d.Locks, l)
	got := d.AfterReport(v, g)
	require.Len(t, got.Hits, 2)
	require.Equal(t, orgfacts.Period{From: l.First, Until: v.Key.Day}, got.Hits[1].Overlap)
	d.Locks[0].State = "CHECKING"
	got = d.AfterReport(v, g)
	require.Equal(t, "WAIT_LOCK", got.Action)
	require.Len(t, got.Hits, 2)
	require.Empty(t, got.Extra)
}
