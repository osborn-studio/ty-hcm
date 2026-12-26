// 本人异议、当面逐项核对、现场查验分开留证，任何重派不得继承旧确认。
package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/identity"
)

// responseFixture 原单和本人由真实服务边界定位，测试只代替命令和证据端。
type responseFixture struct {
	selfFixture                   // 已核会话
	state       EntryVerification // 已存原单
	target      data.FormTarget   // 防旧页面
	events      int               // 成功办理次数
}

// LoadResponse 仅本人本单可读取，按领取的资料版次留证。
func (f *responseFixture) LoadResponse(_ context.Context, _ *ent.Tx, s identity.EntryScope, t data.FormTarget) (EntryVerification, error) {
	if t != f.target || s.Case != t.Case {
		return EntryVerification{}, identity.ErrEntryHidden
	}
	return f.state, nil
}

// StoreResponse 同步写本版本人证据。
func (f *responseFixture) StoreResponse(_ context.Context, _ *ent.Tx, _ identity.EntryScope, change ResponseChange) error {
	f.state = change.State
	f.events++
	return nil
}

// sampleResponse 使用平台入口及核准的资料版本。
func sampleResponse(t *testing.T) (*responseFixture, ResponseService, SelfResponse) {
	f := &responseFixture{state: verifiedSample(t), target: data.FormTarget{Case: 4, Revision: 2, Version: 6, Epoch: 1}}
	return f, ResponseService{Session: f, Port: f}, SelfResponse{Token: "fixture", Target: f.target, Action: "DISPUTE", Request: "report", Fields: []string{"phone"}, Reason: "号码有误"}
}

// fullMeeting 逐项核卡、证件和非照片项，核对者以独立回执为准。
func fullMeeting(v EntryVerification) Meeting {
	m := Meeting{LoginReason: "本人设备不可用", By: reviewHR().Stamp(), Proof: 3, At: time.Now().UTC(), Version: v.Version, Items: map[string]int32{}}
	for _, key := range v.Items() {
		m.Items[key] = v.generation(key)
	}
	return m
}

// TestPER0036Dispute 本人有误不得用面核覆盖，必须改正并重新认可。
func TestPER0036Dispute(t *testing.T) {
	f, s, q := sampleResponse(t)
	tx := &ent.Tx{}
	require.NoError(t, s.Respond(t.Context(), tx, q))
	require.False(t, f.state.Ready())
	require.Error(t, f.state.Meet(reviewHR(), fullMeeting(f.state)))
	q.Action, q.Fields, q.Reason = "CONFIRM", nil, ""
	require.Error(t, s.Respond(t.Context(), tx, q))
	// 改其他项不消除异议，正确更正后仍要本人重新确认。
	require.NoError(t, f.state.Changed([]string{"bank.photo"}))
	require.Error(t, s.Respond(t.Context(), tx, q))
	require.NoError(t, f.state.Changed([]string{"phone"}))
	require.Error(t, f.state.Meet(reviewHR(), fullMeeting(f.state)))
	require.NoError(t, s.Respond(t.Context(), tx, q))
	require.True(t, f.state.Confirmed())
	require.NoError(t, f.state.Changed([]string{"phone"}))
	require.False(t, f.state.Confirmed())
	require.Equal(t, 2, f.events)
}

// TestPER0036ApprovedDispute 已批准核实无误仍需本人认可，确需改动时终止重开。
func TestPER0036ApprovedDispute(t *testing.T) {
	f, s, q := sampleResponse(t)
	tx := &ent.Tx{}
	f.state.Stage = "PENDING_ARRIVAL"
	require.NoError(t, s.Respond(t.Context(), tx, q))
	require.Error(t, f.state.Changed([]string{"phone"}))
	require.Error(t, f.state.Resolve(reviewHR(), "", false))
	require.NoError(t, f.state.Resolve(reviewHR(), "已核对原件", false))
	require.Equal(t, "已核对原件", f.state.Answer.Finding)
	require.Equal(t, reviewHR().Stamp(), f.state.Answer.CheckedBy)
	require.False(t, f.state.MayArrive(ReviewActor{Arrival: true}))
	require.Error(t, f.state.Meet(reviewHR(), fullMeeting(f.state)))
	// 能登录时由本人认可核实结果。
	q.Action, q.Fields, q.Reason = "CONFIRM", nil, ""
	require.NoError(t, s.Respond(t.Context(), tx, q))
	require.True(t, f.state.MayArrive(arrivalActor()))
	require.False(t, f.state.MayArrive(reviewHR()))
}

// arrivalActor 店长具有现场查验权但没有核卡权。
func arrivalActor() ReviewActor {
	return ReviewActor{Arrival: true, Member: 20, Binding: 21, Epoch: 1, Actor: "shop", Authority: "arrival"}
}

// TestPER0036Reopen 审批中先撤回，批准后确认有错只能终止原单重开。
func TestPER0036Reopen(t *testing.T) {
	f, s, q := sampleResponse(t)
	f.state.Stage = "APPROVING"
	require.NoError(t, s.Respond(t.Context(), &ent.Tx{}, q))
	require.Error(t, f.state.Changed([]string{"phone"}))
	require.Equal(t, "WITHDRAW", f.state.DisputeAction())
	// 待到岗原单绝不以办理人自改替代新修订。
	f.state.Stage = "PENDING_ARRIVAL"
	require.NoError(t, f.state.Resolve(reviewHR(), "原件确实不符", true))
	require.Equal(t, "REOPEN", f.state.DisputeAction())
	require.Error(t, f.state.Meet(reviewHR(), fullMeeting(f.state)))
	require.False(t, f.state.MayArrive(arrivalActor()))
}

// TestPER0036Meeting 未确认可明示送审，实到须逐项通过，重新指派后旧证据作废。
func TestPER0036Meeting(t *testing.T) {
	v := verifiedSample(t)
	require.Equal(t, "本人未确认", v.ConfirmationLabel())
	v.Stage, v.LoginUnavailable = "PENDING_ARRIVAL", true
	require.False(t, v.MayArrive(arrivalActor()))
	m := fullMeeting(v)
	require.Error(t, v.Meet(arrivalActor(), m))
	noCard := reviewHR()
	noCard.Card = false
	require.Error(t, v.Meet(noCard, m))
	delete(m.Items, "bank.holder")
	require.Error(t, v.Meet(reviewHR(), m))
	// 仅完整有权的当面核对才可供到岗人使用。
	require.NoError(t, v.Meet(reviewHR(), fullMeeting(v)))
	require.True(t, v.MayArrive(arrivalActor()))
	assertNewAssignment(t, &v)
}

// assertNewAssignment 同一自然人换绑也不继承本人、面核或核验结论。
func assertNewAssignment(t *testing.T, v *EntryVerification) {
	next := reviewHR()
	next.Binding++
	old := fullMeeting(*v)
	require.NoError(t, v.Reassign(next))
	require.False(t, v.MayArrive(arrivalActor()))
	require.False(t, v.Confirmed())
	require.Empty(t, v.Results)
	require.Error(t, v.Meet(next, old))
}

// TestPER0036ResponseGuard 错单、缺原因、错代次和冒领都不留证。
func TestPER0036ResponseGuard(t *testing.T) {
	f, s, q := sampleResponse(t)
	for _, edit := range []func(*SelfResponse){
		func(q *SelfResponse) { q.Reason = " " }, func(q *SelfResponse) { q.Reason = "无\n效" },
		func(q *SelfResponse) { q.Fields = []string{"seat"} }, func(q *SelfResponse) { q.Token = "other" },
		func(q *SelfResponse) { q.Target.Case++ }, func(q *SelfResponse) { q.Target.Epoch++ },
	} {
		bad := q
		edit(&bad)
		require.Error(t, s.Respond(t.Context(), &ent.Tx{}, bad))
	}
	require.Zero(t, f.events)
}

// TestPER0036ResponseActions 本人可核对代录，未处理异议和只读终态不开放确认。
func TestPER0036ResponseActions(t *testing.T) {
	f, s, q := sampleSelf()
	f.facts.Form.Mode, f.facts.Form.Stage = "PROXY", "VERIFY"
	f.facts.CanRespond = true
	v, err := s.Read(t.Context(), &ent.Tx{}, q.Token, q.Target.Case)
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"CONFIRM", "DISPUTE"}, v.Actions)
	require.Empty(t, v.Allowed)
	f.facts.AnswerState = "CHECK"
	v, err = s.Read(t.Context(), &ent.Tx{}, q.Token, q.Target.Case)
	require.NoError(t, err)
	require.Empty(t, v.Actions)
	// 已办理成功后只读，即使上游仍留有待确认标志也不开放。
	f.facts.AnswerState, f.facts.Form.Stage, f.facts.Staff = "", "COMPLETED", "0001"
	v, err = s.Read(t.Context(), &ent.Tx{}, q.Token, q.Target.Case)
	require.NoError(t, err)
	require.Empty(t, v.Actions)
}

// TestPER0036ConfirmReassignment 旧确认和当面记录重派时确实失效。
func TestPER0036ConfirmReassignment(t *testing.T) {
	f, s, q := sampleResponse(t)
	q.Action, q.Fields, q.Reason = "CONFIRM", nil, ""
	require.NoError(t, s.Respond(t.Context(), &ent.Tx{}, q))
	require.True(t, f.state.Confirmed())
	assertNewAssignment(t, &f.state)
}

// TestPER0036NoDelegate 处理本人异议时，改动其他项及当面查验都不能恢复到岗。
func TestPER0036NoDelegate(t *testing.T) {
	f, s, q := sampleResponse(t)
	f.state.Stage, f.state.LoginUnavailable = "PENDING_ARRIVAL", true
	require.NoError(t, f.state.Meet(reviewHR(), fullMeeting(f.state)))
	require.NoError(t, s.Respond(t.Context(), &ent.Tx{}, q))
	require.False(t, f.state.MayArrive(arrivalActor()))
	require.NoError(t, f.state.FlagArrival(arrivalActor(), "查验异常"))
	require.NoError(t, f.state.ResolveArrival(reviewHR(), "核对本人证件"))
	require.False(t, f.state.MayArrive(arrivalActor()))
	require.Equal(t, "CHECK", f.state.Answer.State)
}
