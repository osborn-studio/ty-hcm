// 只读重认、补交和状态显示不能沿用原填写权限。
package service

import (
	kerr "github.com/go-kratos/kratos/v2/errors"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// TestPER0035Supplement 在职兼用仅能补本单缺件，逐项列原因并确认只读版次。
func TestPER0035Supplement(t *testing.T) {
	f, s, q := sampleSelf()
	f.facts.Form.Stage = "SUPPLEMENT"
	f.facts.Plan = perstore.EntryPlan{Stage: "SUPPLEMENT", ReadOnly: true, Collect: perstore.IDPhoto}
	f.facts.Form.Content.Returns = map[string]data.FormReturn{"identity.photo": {Reason: 1, Edition: 2}, "name": {Reason: 2, Edition: 3, ReadOnly: true}}
	f.facts.Form.Content.Fields = map[string]data.FormValue{"identity.photo": {Ref: 4, Edition: 2}, "name": {Ref: 5, Edition: 3}}
	f.facts.Reasons = map[int64]string{1: "重新拍摄", 2: "核对现名", 3: "内部说明"}
	view, err := s.Read(t.Context(), &ent.Tx{}, q.Token, q.Target.Case)
	require.NoError(t, err)
	require.Equal(t, []string{"identity.photo"}, view.Allowed)
	require.Equal(t, map[string]string{"identity.photo": "重新拍摄", "name": "核对现名"}, view.Reasons)
	// 受限员工只能确认，不得编辑共用资料。
	q.Action = "SUPPLEMENT"
	q.Mask, q.Values = []string{"name"}, map[string]string{"name": "他人"}
	require.Error(t, s.Change(t.Context(), &ent.Tx{}, q))
	assertReturnVersion(t, s, q)
	require.Len(t, f.saved, 1)
}

// TestPER0035SharedReason 沿用的在用资料按情况说明，没有变化时不能说变了。
func TestPER0035SharedReason(t *testing.T) {
	for _, c := range []struct {
		stage  string            // 本人所在阶段
		retake bool              // 原工作是否已截止
		want   map[string]string // 本人看到的原因
	}{
		{"FILL", false, map[string]string{}},
		{"FILL", true, map[string]string{"name": "原工作已截止，请重新核对并确认"}},
		{"SUPPLEMENT", true, map[string]string{"name": "原工作已截止，请重新核对并确认"}},
		{"SUPPLEMENT", false, map[string]string{"name": "在用资料已变化，请核对并确认"}},
	} {
		f, s, q := sampleSelf()
		f.facts.Form.Stage = c.stage
		f.facts.Plan = perstore.EntryPlan{Stage: c.stage, ReadOnly: true, Collect: perstore.IDPhoto}
		f.facts.Form.Content.Retake = c.retake
		f.facts.Form.Content.Returns = map[string]data.FormReturn{"name": {Edition: 3, ReadOnly: true}}
		f.facts.Form.Content.Fields = map[string]data.FormValue{"name": {Ref: 5, Edition: 3, Source: "SHARED"}}
		view, err := s.Read(t.Context(), &ent.Tx{}, q.Token, q.Target.Case)
		require.NoError(t, err)
		// 不写原因时仍要本人逐项确认。
		require.Equal(t, c.want, view.Reasons, "%s %t", c.stage, c.retake)
		require.Equal(t, map[string]int64{"name": 3}, view.Confirm)
	}
}

// TestPER0035SameCard 改变空格不能冒充已改卡号。
func TestPER0035SameCard(t *testing.T) {
	f, s, q := sampleSelf()
	f.facts.Form.Stage = "SUPPLEMENT"
	f.facts.Plan = perstore.EntryPlan{Stage: "SUPPLEMENT", Collect: perstore.CardValue}
	f.facts.Form.Content.Returns = map[string]data.FormReturn{"bank.number": {Reason: 1, Edition: 1}}
	f.facts.Form.Content.Fields = map[string]data.FormValue{"bank.number": {Ref: 7, Edition: 1}}
	f.facts.Values["bank.number"] = "000012345678"
	q.Action, q.Mask, q.Values = "SUPPLEMENT", []string{"bank.number"}, map[string]string{"bank.number": "0000 12345678"}
	require.Error(t, s.Change(t.Context(), &ent.Tx{}, q))
	require.Empty(t, f.saved)
}

// assertReturnVersion 重拍和重认均需要按当前版本提交。
func assertReturnVersion(t *testing.T, s SelfService, q SelfInput) {
	q.Mask, q.Values = []string{"identity.photo"}, map[string]string{"identity.photo": "new"}
	q.Confirm = map[string]int64{"name": 2}
	require.Error(t, s.Change(t.Context(), &ent.Tx{}, q))
	q.Confirm["name"] = 3
	require.NoError(t, s.Change(t.Context(), &ent.Tx{}, q))
	q.Mask, q.Values = nil, nil
	require.Error(t, s.Change(t.Context(), &ent.Tx{}, q))
}

// TestPER0035Save 残缺资料允许保存，掩码必须精确且非空。
func TestPER0035Save(t *testing.T) {
	f, s, q := sampleSelf()
	f.facts.Values = map[string]string{}
	q.Action, q.Truth = "SAVE", false
	q.Values = map[string]string{"name": " 合成 "}
	for _, mask := range [][]string{nil, {"name", "name"}, {"name", "phone"}, {"bank.holder"}, {"amount"}} {
		q.Mask = mask
		require.Error(t, s.Change(t.Context(), &ent.Tx{}, q))
	}
	q.Mask = []string{"name"}
	require.NoError(t, s.Change(t.Context(), &ent.Tx{}, q))
	require.Equal(t, "合成", f.saved[0].Values["name"])
	// 未齐全不能提交，给出准确的缺件提示。
	q.Action, q.Truth = "SUBMIT", true
	var missing MissingEntryFields
	require.ErrorAs(t, s.Change(t.Context(), &ent.Tx{}, q), &missing)
	require.Contains(t, missing, "bank.photo")
	require.NotContains(t, missing, "name")
}

// TestPER0035DisputeGuard 直接提交或补交也必须复核处理状态，暂存仍然可用。
func TestPER0035DisputeGuard(t *testing.T) {
	for _, state := range []string{"CHECK", "REOPEN"} {
		for _, action := range []string{"SUBMIT", "SUPPLEMENT"} {
			f, s, q := sampleSelf()
			f.facts.AnswerState = state
			q.Action, q.Mask, q.Values = action, []string{"phone"}, map[string]string{"phone": "0012345678912"}
			if action == "SUPPLEMENT" {
				f.facts.Form.Stage, f.facts.Plan.Stage, f.facts.Plan.Collect = "SUPPLEMENT", "SUPPLEMENT", perstore.PhoneValue
				f.facts.Form.Content.Returns = map[string]data.FormReturn{"phone": {Reason: 2, Edition: 1}}
			}
			// 本人表单仍可写，不能跳过异议处理。
			require.Error(t, s.Change(t.Context(), &ent.Tx{}, q), "%s %s", state, action)
			require.Empty(t, f.saved)
			q.Action, q.Truth = "SAVE", false
			require.NoError(t, s.Change(t.Context(), &ent.Tx{}, q))
		}
	}
}

// TestPER0035NoArrivalFact 缺报到证据不作已报到声明。
func TestPER0035NoArrivalFact(t *testing.T) {
	f, s, q := sampleSelf()
	f.facts.Form.Stage = "TERMINATED"
	v, err := s.Read(t.Context(), &ent.Tx{}, q.Token, q.Target.Case)
	require.NoError(t, err)
	require.NotContains(t, v.Message, "已报到")
	require.Contains(t, v.Message, "联系 HR")
	require.Empty(t, v.Values)
	require.Empty(t, v.Actions)
	f.facts.ArrivalState = "ABSENT"
	v, err = s.Read(t.Context(), &ent.Tx{}, q.Token, q.Target.Case)
	require.NoError(t, err)
	require.Equal(t, "本次入职未办成，请联系 HR", v.Message)
}

// TestPER0035Status 终态和受阻提示只带本人可见结果，已取消不再取资料。
func TestPER0035Status(t *testing.T) {
	for stage, want := range map[string]string{
		"APPROVAL_BLOCKED": "公司正在审批", "RESULT_UNKNOWN": "已报到，公司正在核实办理结果", "BLOCKED": "已报到，正在办理",
		"DATE_BLOCKED": "已报到，公司正在核实入职日期", "TERMINATED": "已报到，入职未办成，请联系 HR",
		"CANCELLED": "已报到，入职未办成，请联系 HR", "COMPLETED": "已入职",
	} {
		f, s, q := sampleSelf()
		f.facts.Form.Stage, f.facts.Staff, f.facts.ArrivalState = stage, "00123", "REPORT"
		v, err := s.Read(t.Context(), &ent.Tx{}, q.Token, q.Target.Case)
		require.NoError(t, err)
		require.Equal(t, want, v.Message)
		require.Empty(t, v.Allowed)
		// 只有已经入职可见实际工号。
		require.Equal(t, stage == "COMPLETED", v.Staff == "00123")
		if stage == "CANCELLED" {
			require.Empty(t, v.Values)
			require.Empty(t, v.Offer)
		}
	}
}

// TestPER58NoReport 未报到的取消和终止不应错称已经报到。
func TestPER58NoReport(t *testing.T) {
	for stage, want := range map[string]string{"CANCELLED": "这次入职已取消，如果已经到岗，马上联系 HR", "TERMINATED": "本次入职未办成，请联系 HR"} {
		f, s, q := sampleSelf()
		f.facts.Form.Stage, f.facts.ArrivalState = stage, ""
		view, err := s.Read(t.Context(), &ent.Tx{}, q.Token, q.Target.Case)
		require.NoError(t, err)
		require.Equal(t, want, view.Message)
		require.Empty(t, view.Values)
	}
}

// TestPER58Reasons 前端只按业务原因分流，日期只显示这次改期内核实的缺额日。
func TestPER58Reasons(t *testing.T) {
	shortage := directory.DateShortage{"2027-01-01", "2027-01-03"}
	require.ErrorIs(t, shortage, directory.ErrConflict)
	got := kerr.FromError(approvalError(shortage))
	require.Equal(t, int32(409), got.Code)
	require.Equal(t, "PER_ENTRY_CAPACITY", got.Reason)
	require.Equal(t, "入职编制不足：2027-01-01、2027-01-03", got.Message)
	// 同名核实和跨日补记不得落入通用过期处理。
	require.Equal(t, "PER_NAME_RECHECK", kerr.FromError(approvalError(directory.ErrNameRecheck)).Reason)
	require.ErrorIs(t, directory.ErrEntryOwnerLapsed, directory.ErrConflict)
	require.Equal(t, "PER_ENTRY_OWNER_LAPSED", kerr.FromError(approvalError(directory.ErrEntryOwnerLapsed)).Reason)
	require.Equal(t, "PER_EXIT_RECHECK", kerr.FromError(approvalError(directory.ErrExitRecheck)).Reason)
	require.Equal(t, "PER_CONFLICT", kerr.FromError(approvalError(directory.ErrConflict)).Reason)
}
