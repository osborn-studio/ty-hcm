// 正常未到由一人留因，已到且未办成须核实原单和实际出勤后再决定。
package service

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// absenceSample 原计划日尚未到，已锁内核实员工没来。
func absenceSample() (ArrivalCase, ArrivalGrant, Absence) {
	v, g, _ := arrivalSample()
	v.Now = v.Now.AddDate(0, 0, -2)
	v.Fact = ArrivalFact{State: "ABSENT"}
	v.Inspection = ArrivalInspection{}
	return v, g, Absence{Key: v.Key, Expected: v.Version, Reason: "本人告知无法到店", Evidence: 7}
}

// TestPER0043Absence 单独确认即可，无须等到计划日或审批，可在仅等核号时办理。
func TestPER0043Absence(t *testing.T) {
	v, g, q := absenceSample()
	require.Equal(t, "CANCEL", v.Absent(g, q))
	g.Role, g.Actor = "STORE", arrivalActor()
	require.Equal(t, "CANCEL", v.Absent(g, q))
	for _, reason := range []string{"", " ", "资料\n错误", strings.Repeat("字", 501)} {
		q.Reason = reason
		require.Equal(t, "DENY", v.Absent(g, q))
	}
}

// TestPER0043AlreadyHere 消息待核、查验、已有报到、受阻或改期在办均禁止未到。
func TestPER0043AlreadyHere(t *testing.T) {
	for _, edit := range []func(*ArrivalCase){
		func(v *ArrivalCase) { v.Fact.State = "MESSAGE" }, func(v *ArrivalCase) { v.Fact.State = "PRESENT" }, func(v *ArrivalCase) { v.Fact.State = "" },
		func(v *ArrivalCase) { v.Fact.Episode = "earlier" }, func(v *ArrivalCase) { v.Fact.Actual = "2028-02-24" }, func(v *ArrivalCase) { v.Inspection.ID = 4 },
		func(v *ArrivalCase) { v.Change = "APPROVING" }, func(v *ArrivalCase) { v.Execution = "BLOCKED" }, func(v *ArrivalCase) { v.Execution = "APPLIED" },
		func(v *ArrivalCase) { v.Execution = "CHECKING" }, func(v *ArrivalCase) { v.NumberExhausted = true }, func(v *ArrivalCase) { v.Version++ },
		func(v *ArrivalCase) { v.Review.Answer.State = "CHECK" }, func(v *ArrivalCase) { v.Review.ArrivalIssue = true },
	} {
		v, g, q := absenceSample()
		edit(&v)
		require.Equal(t, "DENY", v.Absent(g, q))
	}
}

// TestPER0043NoShowScope 仅经办、跨店或本人均无权确认未入职。
func TestPER0043NoShowScope(t *testing.T) {
	for _, edit := range []func(*ArrivalGrant){
		func(g *ArrivalGrant) { g.Actor.Arrival = false }, func(g *ArrivalGrant) { g.Scope.Store++ }, func(g *ArrivalGrant) { g.Actor.Actor = "subject" },
	} {
		v, g, q := absenceSample()
		edit(&g)
		require.Equal(t, "DENY", v.Absent(g, q))
	}
}

// closureSample 已证实锁定持续有效，处理人独立，实到出勤已交接但仍有未结项。
func closureSample() EntryClosure {
	v, _, _ := arrivalSample()
	v.Execution, v.Review.Stage = "BLOCKED", "DATE_BLOCKED"
	v.Fact.Actual, v.Inspection.Actual = "2028-02-24", "2028-02-24"
	actor := reviewHR()
	actor.Actor, actor.Member, actor.Binding = "closer", 31, 32
	k := ClosureBasis{Key: v.Key, Version: v.Version, Block: 19, Operator: actor.Stamp(), Digest: "frozen"}
	return EntryClosure{Case: v, Frozen: k, Current: k, Granted: true, Participants: []string{"hr", "previous", "proposer", "inspector"},
		Evidence: 21, Reason: "核实无法按实际日办理", Attempts: "NOT_APPLIED", Sealed: true, Unique: true, AuthorityChecked: true,
		AttendanceChecked: true, Handoff: 91, Lock: LockClosure{Active: true, ApprovedByTwo: true, Overlaps: true, Final: true}, SeatHeld: true, NumberHeld: true}
}

// TestPER0043Independent 终止只退仍有的未转实预留，保留报到、未结跟进和原单历史。
func TestPER0043Independent(t *testing.T) {
	c := closureSample()
	plan := c.Decide()
	require.Equal(t, "TERMINATE", plan.Action)
	require.True(t, plan.ReturnSeat && plan.ReturnNumber && plan.FollowAttendance)
	c.SeatHeld, c.NumberHeld = false, false
	plan = c.Decide()
	require.False(t, plan.ReturnSeat || plan.ReturnNumber)
	// 已结原单只能回读，不能重退。
	c.Case.Execution = "TERMINATED"
	plan = c.Decide()
	require.Equal(t, "REPLAY", plan.Action)
	require.False(t, plan.ReturnSeat || plan.ReturnNumber)
}

// TestPER0043Avoid 实际与代理自然人均须回避，同人换号不行。
func TestPER0043Avoid(t *testing.T) {
	for _, actor := range []string{"subject", "previous", "proposer", "inspector", "hr", "alias"} {
		c := closureSample()
		c.Case.Aliases = map[string]string{"alias": "previous"}
		c.Current.Operator.Actor = actor
		c.Frozen = c.Current
		require.Equal(t, "INVALIDATE", c.Decide().Action)
	}
}

// TestPER0043StaleClosure 处置人失权、换绑或原指令版本改变即废止旧资格。
func TestPER0043StaleClosure(t *testing.T) {
	for _, edit := range []func(*EntryClosure){
		func(c *EntryClosure) { c.Granted = false }, func(c *EntryClosure) { c.Current.Operator.Epoch++ }, func(c *EntryClosure) { c.Current.Block++ },
		func(c *EntryClosure) { c.Case.Key.Generation++ }, func(c *EntryClosure) { c.Case.Version++ }, func(c *EntryClosure) { c.Current.Digest = "changed" },
	} {
		c := closureSample()
		edit(&c)
		require.Equal(t, "INVALIDATE", c.Decide().Action)
	}
}

// TestPER0043Pending 锁待核、普通缺额、出勤未交接、结果不明等不得直接关闭。
func TestPER0043Pending(t *testing.T) {
	for _, edit := range []func(*EntryClosure){
		func(c *EntryClosure) { c.Attempts = "UNKNOWN" }, func(c *EntryClosure) { c.Case.Change = "APPROVING" }, func(c *EntryClosure) { c.Sealed = false },
		func(c *EntryClosure) { c.Unique = false }, func(c *EntryClosure) { c.Lock.Active = false }, func(c *EntryClosure) { c.Lock.Final = false },
		func(c *EntryClosure) { c.Lock.ApprovedByTwo = false }, func(c *EntryClosure) { c.Lock.Overlaps = false }, func(c *EntryClosure) { c.Handoff = 0 },
		func(c *EntryClosure) { c.AuthorityChecked = false }, func(c *EntryClosure) { c.AttendanceChecked = false }, func(c *EntryClosure) { c.Lock = LockClosure{} },
		func(c *EntryClosure) { c.Case.Execution = "READY" }, func(c *EntryClosure) { c.Case.Execution = "APPLIED" },
		// 查验记录与实际报到不一致必须先核实。
		func(c *EntryClosure) { c.Case.Inspection.Fact++ }, func(c *EntryClosure) { c.Case.Inspection.Actual = c.Case.Key.Day },
		func(c *EntryClosure) { c.Case.Fact.Edition++ }, func(c *EntryClosure) { c.Case.Inspection.Key.Case++ },
	} {
		c := closureSample()
		edit(&c)
		plan := c.Decide()
		require.NotEqual(t, "TERMINATE", plan.Action)
		require.False(t, plan.ReturnNumber || plan.ReturnSeat)
	}
}

// TestPER0043Correction 已批准资料有误必须先登记受阻，核实无误留待原步骤。
func TestPER0043Correction(t *testing.T) {
	v, g, _ := arrivalSample()
	v.Review.ArrivalIssue = true
	require.Equal(t, "VERIFY", v.Correction(g, "待核实", false))
	require.Equal(t, "BLOCK", v.Correction(g, "确需更正证件", true))
	v.Execution = "APPLIED"
	require.Equal(t, "DENY", v.Correction(g, "确认有误", true))
}

// TestPER0043AbsenceReopen 确认真未到后原单留下事实、核实依据及登记时间，可以依法重开。
func TestPER0043AbsenceReopen(t *testing.T) {
	v, g, q := absenceSample()
	require.Equal(t, "CANCEL", v.Absent(g, q))
	v.Execution, v.Review.Stage = "TERMINATED", "CANCELLED"
	v.Fact.ID, v.Fact.Edition, v.Fact.Source, v.Fact.ReportedAt = 82, 1, q.Evidence, v.Now
	v.Version++
	s := reissueSample()
	s.Source = v
	p, err := s.Plan()
	require.NoError(t, err)
	require.Equal(t, v.Version, p.Key.EndVersion)
	require.Empty(t, p.Episode)
	// 未到结论与实到日期或报到凭证矛盾时不能沿用。
	s.Source.Fact.Actual = "2028-02-24"
	_, err = s.Plan()
	require.Error(t, err)
	s.Source.Fact.Actual, s.Source.Fact.Episode = "", "visited"
	_, err = s.Plan()
	require.Error(t, err)
}

// TestPER0043QueryOrder 关联改期先查，原执行次之，均不产生释放计划。
func TestPER0043QueryOrder(t *testing.T) {
	for _, state := range []string{"CHECKING", "UNKNOWN"} {
		c := closureSample()
		c.Case.Change, c.Case.Execution = state, state
		require.Equal(t, EntryClosePlan{Action: "QUERY_CHANGE"}, c.Decide())
		c.Case.Execution = "BLOCKED"
		require.Equal(t, EntryClosePlan{Action: "QUERY_CHANGE"}, c.Decide())
		c.Case.Change, c.Case.Execution = "NONE", state
		require.Equal(t, EntryClosePlan{Action: "QUERY_ENTRY"}, c.Decide())
	}
	c := closureSample()
	c.Attempts = "UNKNOWN"
	require.Equal(t, EntryClosePlan{Action: "QUERY_ENTRY"}, c.Decide())
}
