// 核实受影响项目、接手阶段、代录逐项权限和当面确认的边界。
package service

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// TestPER0036AffectedDisputes 有效期与持卡人由关联修改触发，只处理本次覆盖的部分。
func TestPER0036AffectedDisputes(t *testing.T) {
	f, s, q := sampleResponse(t)
	q.Fields = []string{"identity.expiry", "bank.holder", "phone"}
	require.NoError(t, s.Respond(t.Context(), &ent.Tx{}, q))
	require.NoError(t, f.state.Changed([]string{"identity.photo"}))
	require.Equal(t, []string{"bank.holder", "phone"}, f.state.Answer.Keys)
	require.NoError(t, f.state.Changed([]string{"name"}))
	require.Equal(t, []string{"phone"}, f.state.Answer.Keys)
	require.Equal(t, "CHECK", f.state.Answer.State)
	require.NoError(t, f.state.Changed([]string{"phone"}))
	require.Equal(t, "ACCEPT", f.state.Answer.State)
}

// TestPER0036AssignmentGuard 在审和结果未知不许接手，正常接手保留异议。
func TestPER0036AssignmentGuard(t *testing.T) {
	f, s, q := sampleResponse(t)
	require.NoError(t, s.Respond(t.Context(), &ent.Tx{}, q))
	next := reviewHR()
	next.Binding++
	for _, stage := range []string{"APPROVING", "APPROVAL_BLOCKED", "DATE_APPROVING", "RESULT_UNKNOWN", "COMPLETED", "CANCELLED", "TERMINATED", ""} {
		v := f.state
		v.Stage = stage
		require.Error(t, v.Reassign(next), stage)
		require.Equal(t, reviewHR().Stamp(), v.Owner)
	}
	// 接手不会把待核实改成待认可。
	require.NoError(t, f.state.Reassign(next))
	require.Equal(t, "CHECK", f.state.Answer.State)
	require.Equal(t, q.Fields, f.state.Answer.Keys)
}

// TestPER0036LoginRequired 登录状态只作提示，HR 的当面声明和原因才构成核对依据。
func TestPER0036LoginRequired(t *testing.T) {
	v := verifiedSample(t)
	v.Stage = "ARRIVAL"
	m := fullMeeting(v)
	// 账号入口存在或已激活都不能替代有权 HR 的当面声明。
	require.NoError(t, v.Meet(reviewHR(), m))
	require.True(t, v.MayArrive(arrivalActor()))
	for _, bad := range []string{"", " ", "不\n能"} {
		v := verifiedSample(t)
		v.Stage = "ARRIVAL"
		m.LoginReason = bad
		require.Error(t, v.Meet(reviewHR(), m))
	}
}

// TestPER0036MeetingConsent 先处理自己的异议，再逐项核对本人当场认可。
func TestPER0036MeetingConsent(t *testing.T) {
	f, s, q := sampleResponse(t)
	v := &f.state
	v.LoginUnavailable, v.Stage = true, "ARRIVAL"
	q.Fields = []string{"bank.holder", "identity.expiry"}
	require.NoError(t, s.Respond(t.Context(), &ent.Tx{}, q))
	m := fullMeeting(*v)
	m.Acknowledged = map[string]int32{"bank.holder": 1, "identity.expiry": 1}
	require.Error(t, v.Meet(reviewHR(), m))
	require.NoError(t, v.Resolve(reviewHR(), "核实无误", false))
	// 已经核实有误则必须重开。
	wrong := *v
	wrong.Answer.State = "REOPEN"
	require.Error(t, wrong.Meet(reviewHR(), m))
	require.NoError(t, v.Meet(reviewHR(), m))
	require.True(t, v.MayArrive(arrivalActor()))
	require.Equal(t, "已当面核对", v.ConfirmationLabel())
	require.False(t, v.Confirmed())
}

// TestPER0036MeetingCorrected 改动关联字段后仍须逐项认可原异议，不接受缺项或旧代次。
func TestPER0036MeetingCorrected(t *testing.T) {
	f, s, q := sampleResponse(t)
	q.Fields = []string{"bank.holder", "identity.expiry"}
	require.NoError(t, s.Respond(t.Context(), &ent.Tx{}, q))
	v := &f.state
	require.NoError(t, v.Changed([]string{"name", "identity.photo"}))
	v.LoginUnavailable, v.Stage = true, "ARRIVAL"
	m := fullMeeting(*v)
	for _, a := range []map[string]int32{nil, {"bank.holder": 2}, {"bank.holder": 2, "identity.expiry": 1}, {"bank.holder": 2, "phone": 1}} {
		m.Acknowledged = a
		require.Error(t, v.Meet(reviewHR(), m))
	}
	// 只有当前版本的全部有误项可供到岗复验。
	m.Acknowledged = map[string]int32{"bank.holder": 2, "identity.expiry": 2}
	require.NoError(t, v.Meet(reviewHR(), m))
	delete(m.Acknowledged, "bank.holder")
	require.True(t, v.MayArrive(arrivalActor()))
	require.Len(t, v.Meeting.Acknowledged, 2)
}

// TestPER0036ProxyMinimum 各自只持有本次代录字段所需的权限，越权不能交给写入端。
func TestPER0036ProxyMinimum(t *testing.T) {
	f, s, q := proxySample()
	f.locked.Actor.Card, f.locked.Actor.Original = false, false
	q.Reason = ProxyReason{Kind: "NO_LOGIN"}
	require.NoError(t, s.Change(t.Context(), &ent.Tx{}, q))
	f.locked.Review.Mode, f.locked.Facts.Form.Mode = "PROXY", "PROXY"
	q.Action, q.Reason = "PROXY_SAVE", ProxyReason{}
	q.Mask, q.Values = []string{"phone"}, map[string]string{"phone": "0012345678912"}
	require.NoError(t, s.Change(t.Context(), &ent.Tx{}, q))
	// 只核本次项目，不能把全套原件交给无权的人。
	require.Len(t, f.changes[1].Edit.Values, 1)
	require.Contains(t, f.changes[1].Edit.Values, "phone")
	q.Mask, q.Values = []string{"bank.number"}, map[string]string{"bank.number": "00123456789123"}
	require.Error(t, s.Change(t.Context(), &ent.Tx{}, q))
	f.locked.Actor.Card = true
	require.NoError(t, s.Change(t.Context(), &ent.Tx{}, q))
	require.Len(t, f.changes, 3)
}

// TestPER0036ProxyWhole 单独改证件只需原件权，整单提交必须另具核卡权。
func TestPER0036ProxyWhole(t *testing.T) {
	f, s, q := proxySample()
	f.locked.Review.Mode, f.locked.Facts.Form.Mode = "PROXY", "PROXY"
	q.Action, q.Mask, q.Values = "PROXY_SAVE", []string{"identity.photo"}, map[string]string{"identity.photo": "new"}
	f.locked.Actor.Card, f.locked.Actor.Original = true, false
	require.Error(t, s.Change(t.Context(), &ent.Tx{}, q))
	f.locked.Actor.Card, f.locked.Actor.Original = false, true
	require.NoError(t, s.Change(t.Context(), &ent.Tx{}, q))
	// 不能利用空掩码整单提交。
	q.Action, q.Mask, q.Values = "PROXY_SUBMIT", nil, nil
	require.Error(t, s.Change(t.Context(), &ent.Tx{}, q))
	f.locked.Actor.Card, f.locked.Actor.Original = true, false
	require.Error(t, s.Change(t.Context(), &ent.Tx{}, q))
	require.Len(t, f.changes, 1)
}

// TestPER0036UnresolvedFields 关联项须重核，但不抵消对具体资料的异议。
func TestPER0036UnresolvedFields(t *testing.T) {
	for _, field := range []string{"identity.photo", "name", "bank.photo", "identity.kind", "start"} {
		f, s, q := sampleResponse(t)
		q.Fields = []string{"identity.number", "bank.number"}
		require.NoError(t, s.Respond(t.Context(), &ent.Tx{}, q))
		v := &f.state
		require.NoError(t, v.Changed([]string{field}))
		require.Equal(t, "CHECK", v.Answer.State, field)
		require.Equal(t, q.Fields, v.Answer.Keys, field)
		// 逐项纠正后仍须本人认可。
		require.NoError(t, v.Changed([]string{"identity.number"}))
		require.Equal(t, []string{"bank.number"}, v.Answer.Keys)
		require.NoError(t, v.Changed([]string{"bank.number"}))
		require.Equal(t, "ACCEPT", v.Answer.State)
		require.Equal(t, q.Fields, v.Answer.Disputed)
	}
}

// TestPER0036DirectSource 改日期和改银行不能替代重交证件与银行卡原件。
func TestPER0036DirectSource(t *testing.T) {
	f, s, q := sampleResponse(t)
	q.Fields = []string{"identity.expiry", "bank.holder"}
	require.NoError(t, s.Respond(t.Context(), &ent.Tx{}, q))
	v := &f.state
	require.NoError(t, v.Changed([]string{"start", "bank.name"}))
	require.Equal(t, q.Fields, v.Answer.Keys)
	require.Equal(t, int32(2), v.generation("identity.expiry"))
	require.Equal(t, int32(2), v.generation("bank.number"))
	// 新卡图只回应持卡人项，证件有效期仍待核实。
	require.NoError(t, v.Changed([]string{"bank.photo"}))
	require.Equal(t, []string{"identity.expiry"}, v.Answer.Keys)
	require.Equal(t, "CHECK", v.Answer.State)
	require.NoError(t, v.Changed([]string{"identity.photo"}))
	require.Equal(t, "ACCEPT", v.Answer.State)
}

// TestPER0036NameOnly 姓名直接决定持卡人，但不能核销卡号和证件有效期的异议。
func TestPER0036NameOnly(t *testing.T) {
	f, s, q := sampleResponse(t)
	q.Fields = []string{"bank.holder", "bank.number", "identity.expiry"}
	require.NoError(t, s.Respond(t.Context(), &ent.Tx{}, q))
	v := &f.state
	require.NoError(t, v.Changed([]string{"name"}))
	require.Equal(t, []string{"bank.number", "identity.expiry"}, v.Answer.Keys)
	require.Equal(t, "CHECK", v.Answer.State)
	// 不逐项改动时须写明核实结果，之后仍要本人认可。
	require.Error(t, v.Resolve(reviewHR(), "", false))
	require.NoError(t, v.Resolve(reviewHR(), "两项均已核实无误", false))
	require.Equal(t, "ACCEPT", v.Answer.State)
	require.Equal(t, q.Fields, v.Answer.Disputed)
	require.False(t, v.Confirmed())
}
