// 现场确认必须对准原公司的当前单、实际报到版本和亲自查验者。
package service

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// arrivalSample 合成账套在上海，UTC 仍是前一日，原经办 HR 同时具备查验资格。
func arrivalSample() (ArrivalCase, ArrivalGrant, ArrivalRequest) {
	now := time.Date(2028, 2, 25, 16, 15, 0, 0, time.UTC)
	scope := ArrivalScope{Tenant: 1, Book: 2, Company: "A", Store: 3}
	key := ArrivalKey{Scope: scope, Case: 4, Revision: 5, Execution: 6, Generation: 1, Day: "2028-02-26"}
	hr := reviewHR()
	hr.Arrival = true
	grant := ArrivalGrant{Scope: scope, Actor: hr, Role: "HR"}
	// 实际日、查验时刻和登记时刻各自独立。
	fact := ArrivalFact{ID: 7, Edition: 1, Episode: "episode", Actual: key.Day, Source: 8, ReportedAt: now, State: "REPORT"}
	check := ArrivalInspection{ID: 9, Key: key, Fact: 7, Edition: 1, Actual: key.Day, By: hr.Stamp(), At: now,
		Person: true, Original: true, Match: true, Current: true}
	review := EntryVerification{Owner: hr.Stamp(), Stage: "ARRIVAL", Mode: "SELF", DuplicateClear: true, Version: 1}
	v := ArrivalCase{Key: key, Version: 10, Zone: "Asia/Shanghai", Now: now, Subject: "subject", Review: review, Execution: "READY",
		Approved: true, Change: "NONE", Fact: fact, Inspection: check}
	return v, grant, ArrivalRequest{Key: key, Expected: 10, Inspection: 9, Actual: key.Day}
}

// TestPER0040Confirm 原经办或有权门店一人亲验即可，原经办离职不影响另有权人。
func TestPER0040Confirm(t *testing.T) {
	v, a, q := arrivalSample()
	require.True(t, v.CanInspect(a))
	require.Equal(t, "CONFIRM", v.Confirm(a, q))
	a.Actor = arrivalActor()
	a.Role = "STORE"
	v.Inspection.By = a.Actor.Stamp()
	v.Review.Owner = ReviewStamp{}
	require.Equal(t, "CONFIRM", v.Confirm(a, q))
	// 不能把只有办理权限的人当成查验人。
	a.Actor.Arrival = false
	require.Equal(t, "DENY", v.Confirm(a, q))
}

// TestPER0040NoOriginal 当前已不能看本单证件，旧亲验不能替代现有资格。
func TestPER0040NoOriginal(t *testing.T) {
	v, a, q := arrivalSample()
	a.Actor.Original = false
	require.False(t, v.CanInspect(a))
	require.False(t, v.Review.MayArrive(a.Actor))
	require.Equal(t, "DENY", v.Confirm(a, q))
	v, a, change := actualChange()
	a.Actor.Original = false
	require.Equal(t, "DENY", change.Propose(v, a).Action)
}

// TestPER0040Scope 门店、公司、账套、身份与回避各自核准。
func TestPER0040Scope(t *testing.T) {
	for _, edit := range []func(*ArrivalGrant){
		func(g *ArrivalGrant) { g.Scope.Tenant++ }, func(g *ArrivalGrant) { g.Scope.Store++ }, func(g *ArrivalGrant) { g.Scope.Book++ },
		func(g *ArrivalGrant) { g.Scope.Company = "B" }, func(g *ArrivalGrant) { g.Role = "PLAN" }, func(g *ArrivalGrant) { g.Actor.Arrival = false },
		func(g *ArrivalGrant) { g.Actor.Epoch = 0 }, func(g *ArrivalGrant) { g.Actor.Actor = "subject" }, func(g *ArrivalGrant) { g.Actor.Actor = "alias" },
	} {
		v, a, q := arrivalSample()
		v.Aliases = map[string]string{"alias": "subject"}
		edit(&a)
		v.Inspection.By = a.Actor.Stamp()
		require.False(t, v.CanInspect(a))
		require.Equal(t, "DENY", v.Confirm(a, q))
	}
}

// TestPER0040Evidence 拒绝漏验本人、原件、错版、代签和未核实冲突。
func TestPER0040Evidence(t *testing.T) {
	for _, edit := range []func(*ArrivalCase){
		func(v *ArrivalCase) { v.Inspection.Person = false }, func(v *ArrivalCase) { v.Inspection.Original = false }, func(v *ArrivalCase) { v.Inspection.Match = false },
		func(v *ArrivalCase) { v.Inspection.By.Binding++ }, func(v *ArrivalCase) { v.Inspection.Edition++ }, func(v *ArrivalCase) { v.Inspection.Fact++ },
		func(v *ArrivalCase) { v.Inspection.Key.Generation++ }, func(v *ArrivalCase) { v.Inspection.Current = false }, func(v *ArrivalCase) { v.Fact.Source = 0 },
		func(v *ArrivalCase) { v.Fact.State = "MESSAGE" }, func(v *ArrivalCase) { v.Review.ArrivalIssue = true }, func(v *ArrivalCase) { v.Review.Answer.State = "CHECK" },
		func(v *ArrivalCase) { v.Review.DuplicateClear = false }, func(v *ArrivalCase) { v.Review.Mode = "PROXY" }, func(v *ArrivalCase) { v.Approved = false },
		func(v *ArrivalCase) { v.Version++ }, func(v *ArrivalCase) { v.Review.Stage = "CANCELLED" }, func(v *ArrivalCase) { v.Change = "APPROVING" },
	} {
		v, a, q := arrivalSample()
		edit(&v)
		require.Equal(t, "DENY", v.Confirm(a, q))
	}
}

// TestPER0040Actual 早到或推迟都按真实日改期，不能把未来日期当作实际日期。
func TestPER0040Actual(t *testing.T) {
	for _, day := range []string{"2028-02-24", "2028-02-27"} {
		v, a, q := arrivalSample()
		v.Now = v.Now.AddDate(0, 0, 2)
		v.Inspection.At, v.Fact.ReportedAt = v.Now, v.Now
		v.Inspection.Actual, v.Fact.Actual, q.Actual = day, day, day
		require.Equal(t, "CHANGE_DATE", v.Confirm(a, q))
		q.Actual = q.Key.Day
		require.Equal(t, "DENY", v.Confirm(a, q))
	}
	// 同一绝对时刻在 UTC 账套还是 25 日。
	v, a, q := arrivalSample()
	v.Zone = "UTC"
	require.Equal(t, "DENY", v.Confirm(a, q))
	v.Zone = "Local"
	require.Equal(t, "DENY", v.Confirm(a, q))
}

// TestPER0040Replay 重复请求只回已保存结果，旧尝试和换人不能冒领。
func TestPER0040Replay(t *testing.T) {
	v, a, q := arrivalSample()
	v.Saved = &ArrivalConfirmation{ID: 15, Request: q, By: a.Actor.Stamp(), Fact: v.Fact.ID, Edition: v.Fact.Edition}
	v.Review.Stage, v.Execution, v.Version = "COMPLETED", "APPLIED", 11
	require.False(t, v.CanInspect(a))
	require.Equal(t, "REPLAY", v.Confirm(a, q))
	// 原身份丢失或实际日改变，不能凭请求号读取。
	a.Actor.Binding++
	require.Equal(t, "DENY", v.Confirm(a, q))
	a.Actor.Binding--
	q.Actual = "2028-02-24"
	require.Equal(t, "DENY", v.Confirm(a, q))
	v.Saved = nil
	v.Execution = "CHECKING"
	require.Equal(t, "QUERY", v.Confirm(a, arrivalRequest(v)))
}

// arrivalRequest 取锁内版本作为新页呈送值。
func arrivalRequest(v ArrivalCase) ArrivalRequest {
	return ArrivalRequest{Key: v.Key, Expected: v.Version, Inspection: v.Inspection.ID, Actual: v.Fact.Actual}
}

// TestPER0040Resume 恢复时按原查验身份再核，无须重新开放查验照片。
func TestPER0040Resume(t *testing.T) {
	v, a, q := arrivalSample()
	v.Review.Stage = "BLOCKED"
	require.False(t, v.CanInspect(a))
	require.Equal(t, "WAIT", v.Resume(a))
	v.Saved = &ArrivalConfirmation{ID: 15, Request: q, By: a.Actor.Stamp(), Fact: v.Fact.ID, Edition: v.Fact.Edition}
	a.Actor.Original = false
	require.Equal(t, "RESUME", v.Resume(a))
	// 经办兼现场查验不能凭经办身份替代原绑定。
	a.Actor.Epoch++
	require.Equal(t, "WAIT", v.Resume(a))
	a.Actor.Epoch--
	a.Actor.Arrival = false
	require.Equal(t, "WAIT", v.Resume(a))
	v.Execution = "CHECKING"
	require.Equal(t, "QUERY", v.Resume(a))
}

// TestPER0040Terminal 原执行状态误留可办时，也不准在取消、改期或完成后续办。
func TestPER0040Terminal(t *testing.T) {
	v, a, q := arrivalSample()
	v.Saved = &ArrivalConfirmation{ID: 15, Request: q, By: a.Actor.Stamp(), Fact: v.Fact.ID, Edition: v.Fact.Edition}
	for _, stage := range []string{"CANCELLED", "COMPLETED", "DATE_APPROVING", "FILL", "VERIFY"} {
		v.Review.Stage = stage
		require.Equal(t, "WAIT", v.Resume(a))
		require.False(t, v.CanInspect(a))
	}
}

// TestPER0040Proxy 门店可引用已核完整的 HR 面核结论，但不能代其核卡。
func TestPER0040Proxy(t *testing.T) {
	v, a, q := arrivalSample()
	v.Review.Mode, v.Review.LoginUnavailable = "PROXY", true
	a.Role, a.Actor = "STORE", arrivalActor()
	v.Inspection.By = a.Actor.Stamp()
	require.Equal(t, "DENY", v.Confirm(a, q))
	require.NoError(t, v.Review.Meet(reviewHR(), fullMeeting(v.Review)))
	require.Equal(t, "CONFIRM", v.Confirm(a, q))
	v.Review.Answer.State = "CHECK"
	require.Equal(t, "DENY", v.Confirm(a, q))
}

// TestPER0040Exhausted 号尽不能按计划确认、改期或续办，报到亲验仍独立有效。
func TestPER0040Exhausted(t *testing.T) {
	v, a, q := arrivalSample()
	v.NumberExhausted = true
	require.True(t, v.CanInspect(a))
	require.Equal(t, "BLOCKED", v.Confirm(a, q))
	v.Saved = &ArrivalConfirmation{ID: 15, Request: q, By: a.Actor.Stamp(), Fact: v.Fact.ID, Edition: v.Fact.Edition}
	require.Equal(t, "BLOCKED", v.Resume(a))
	v.Execution = "CHECKING"
	require.Equal(t, "QUERY", v.Confirm(a, q))
	require.Equal(t, "QUERY", v.Resume(a))
	// 提前实到不走按原日确认。
	v, a, _ = arrivalEarly()
	v.NumberExhausted = true
	require.Equal(t, "BLOCKED", v.Confirm(a, arrivalRequest(v)))
	require.True(t, v.verifiedVisit())
}

// TestPER0040AwaitNumber 仅等待重核时保留原单和真实未到入口，核出本人原号即可继续。
func TestPER0040AwaitNumber(t *testing.T) {
	v, a, q := arrivalSample()
	v.NumberWaiting = true
	require.Equal(t, "WAIT", v.Confirm(a, q))
	v.Saved = &ArrivalConfirmation{ID: 15, Request: q, By: a.Actor.Stamp(), Fact: v.Fact.ID, Edition: v.Fact.Edition}
	require.Equal(t, "WAIT", v.Resume(a))
	v.Change = "UNKNOWN"
	require.Equal(t, "QUERY", v.Resume(a))
	// 工号侧已核到本人原号，不再等待新号。
	v.Change, v.NumberWaiting = "NONE", false
	require.Equal(t, "RESUME", v.Resume(a))
	x, g, absent := absenceSample()
	x.NumberWaiting = true
	require.Equal(t, "CANCEL", x.Absent(g, absent))
}
