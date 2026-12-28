// 改期申请只重算日期、试用与证件条件，计划申请和亲验申请不可互换。
package service

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// plannedChange 计划尚未到，当前经办有办理权但没有现场到岗资格。
func plannedChange() (ArrivalCase, ArrivalGrant, ArrivalChange) {
	v, g, _ := absenceSample()
	// 原结论依据到新日当天，且没有过期，改期不需要重看原件。
	v.Review.Expiry = ExpiryCheck{State: "CURRENT", Basis: "2028-02-28"}
	g.Actor.Arrival = false
	d := ArrivalDates{Key: v.Key, Expected: v.Version, Known: true, Day: "2028-02-28"}
	return v, g, ArrivalChange{Dates: d, Employment: "FULL", ProbationEnd: d.Day}
}

// actualChange 已来过须按原亲验的实际日重提。
func actualChange() (ArrivalCase, ArrivalGrant, ArrivalChange) {
	v, g, d := arrivalEarly()
	d.Locks = nil
	// 新日就是原结论依据日，原结论仍成立。
	v.Review.Expiry = ExpiryCheck{State: "CURRENT", Basis: v.Key.Day}
	return v, g, ArrivalChange{Dates: d, Employment: "FULL", NoProbation: true}
}

// TestPER0041Plan 经办 HR 或有到岗权的门店可申请计划改期，外店不可。
func TestPER0041Plan(t *testing.T) {
	v, g, c := plannedChange()
	require.Equal(t, "PLAN", c.Propose(v, g).Action)
	g.Actor.Binding++
	require.Equal(t, "DENY", c.Propose(v, g).Action)
	g.Actor, g.Role = arrivalActor(), "STORE"
	require.Equal(t, "PLAN", c.Propose(v, g).Action)
	g.Scope.Store++
	require.Equal(t, "DENY", c.Propose(v, g).Action)
}

// TestPER0041Dates 拒绝同日、无效日、试用期止日小于新日或未作明确选择。
func TestPER0041Dates(t *testing.T) {
	for _, edit := range []func(*ArrivalChange){
		func(c *ArrivalChange) { c.Dates.Day = c.Dates.Key.Day }, func(c *ArrivalChange) { c.Dates.Day = "2027-02-29" },
		func(c *ArrivalChange) { c.ProbationEnd = "" }, func(c *ArrivalChange) { c.NoProbation = true },
		func(c *ArrivalChange) { c.ProbationEnd = "2028-02-27" }, func(c *ArrivalChange) { c.Dates.Expected++ },
		func(c *ArrivalChange) { c.Dates.Key.Generation++ },
	} {
		v, g, c := plannedChange()
		edit(&c)
		require.Equal(t, "DENY", c.Propose(v, g).Action)
	}
}

// TestPER0041Expiry 新日证件失效必须有对准本日、本版、原件及核实说明的有权复核。
func TestPER0041Expiry(t *testing.T) {
	v, g, c := plannedChange()
	// 原结论依据更早的入职日且已过期，新日更晚必须重核。
	v.Review.Expiry = ExpiryCheck{State: "EXPIRED", Basis: "2028-02-24"}
	require.Equal(t, "CHECK_EXPIRY", c.Propose(v, g).Action)
	e := ArrivalExpiry{Key: v.Key, Day: c.Dates.Day, Version: v.Review.Version, Grant: g, Check: reviewProof("identity.expiry")}
	e.Check.At = v.Now
	e.Check.Generation++
	c.Expiry = &e
	// 有重核证据但库里还没有对新日期的结论，仍不能放行。
	require.Equal(t, "CHECK_EXPIRY", c.Propose(v, g).Action)
	v.Review.Expiry.Day = c.Dates.Day
	require.Equal(t, "CHECK_EXPIRY", c.Propose(v, g).Action)
	e.Check.Explanation = "原件已核，补办凭据符合要求"
	require.Equal(t, "PLAN", c.Propose(v, g).Action)
	// 不能复用原有效日获核的记录。
	e.Day = v.Key.Day
	require.Equal(t, "CHECK_EXPIRY", c.Propose(v, g).Action)
	e.Day = c.Dates.Day
	e.Grant.Actor.Original = false
	require.Equal(t, "CHECK_EXPIRY", c.Propose(v, g).Action)
}

// TestPER0041Actual 实到只能由本人亲验且有到岗权的签署人提出，不能套用计划。
func TestPER0041Actual(t *testing.T) {
	v, g, c := actualChange()
	got := c.Propose(v, g)
	require.Equal(t, "ACTUAL", got.Action)
	require.Equal(t, orgfacts.Period{From: v.Fact.Actual, Until: v.Key.Day}, got.Extra)
	g.Actor.Arrival = false
	require.Equal(t, "DENY", c.Propose(v, g).Action)
	g.Actor.Arrival = true
	c.Dates.Day = "2028-02-25"
	require.Equal(t, "DENY", c.Propose(v, g).Action)
	// 计划在审遇到员工已来时必须先结束原申请。
	v.Change = "APPROVING"
	require.Equal(t, "RETURN_FIRST", c.Propose(v, g).Action)
	v.Change = "APPROVED"
	require.Equal(t, "CHECK_RESULTS", c.Propose(v, g).Action)
}

// TestPER0041Prerequisites 不带未核异议、同名、旧查验或未确认代录送审。
func TestPER0041Prerequisites(t *testing.T) {
	for _, edit := range []func(*ArrivalCase){
		func(v *ArrivalCase) { v.Review.DuplicateClear = false }, func(v *ArrivalCase) { v.Review.Mode = "PROXY" },
		func(v *ArrivalCase) { v.Review.Answer.State = "CHECK" }, func(v *ArrivalCase) { v.Review.ArrivalIssue = true },
		func(v *ArrivalCase) { v.Inspection.By.Binding++ }, func(v *ArrivalCase) { v.Fact.State = "MESSAGE" },
		func(v *ArrivalCase) { v.Fact.Edition++ }, func(v *ArrivalCase) { v.Inspection.Match = false },
		func(v *ArrivalCase) { v.Key.Generation++ }, func(v *ArrivalCase) { v.Execution = "TERMINATED" },
	} {
		v, g, c := actualChange()
		edit(&v)
		got := c.Propose(v, g)
		require.NotContains(t, []string{"ACTUAL", "PLAN"}, got.Action)
		require.Empty(t, got.Extra)
	}
}

// TestPER0041Limits 只改计划时锁期不能转原执行受阻，编制按整段复查。
func TestPER0041Limits(t *testing.T) {
	v, g, c := plannedChange()
	_, _, d := arrivalEarly()
	c.Dates.Day, c.Dates.Locks = d.Day, d.Locks
	c.Dates.Locks[0].Effective = v.Now
	c.Dates.Vacancy = allDaysFree
	got := c.Propose(v, g)
	require.Equal(t, "WAIT_LOCK", got.Action)
	require.Empty(t, got.Extra)
	c.Dates.Locks = nil
	c.Dates.Vacancy = func(ArrivalKey, orgfacts.Period) ([]string, bool) { return []string{"2028-02-25"}, true }
	got = c.Propose(v, g)
	require.Equal(t, "WAIT_SEATS", got.Action)
	require.Empty(t, got.Extra)
}
