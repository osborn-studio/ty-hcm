// 异议中的本人入口仍可暂存，受阻进度只反映核准的报到事实。
package service

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// TestPER0035DisputePage 异议未处理仍可对当前可写项暂存，不能代替核实或确认。
func TestPER0035DisputePage(t *testing.T) {
	for _, state := range []string{"CHECK", "REOPEN"} {
		f, s, q := sampleSelf()
		f.facts.AnswerState, f.facts.CanRespond = state, true
		view, err := s.Read(t.Context(), &ent.Tx{}, q.Token, q.Target.Case)
		require.NoError(t, err)
		require.Equal(t, []string{"SAVE"}, view.Actions)
		require.Equal(t, f.facts.Form.Allowed, view.Allowed)
		require.Equal(t, "等待 HR 核实", view.Message)
		// 本人只读时不能凭异议恢复编辑。
		f.facts.Form.Writable = false
		view, err = s.Read(t.Context(), &ent.Tx{}, q.Token, q.Target.Case)
		require.NoError(t, err)
		require.Empty(t, view.Allowed)
		require.Empty(t, view.Actions)
	}
}

// TestPER0035DisputeReturn 仍显示逐项原因和可改项，隐藏重认与补交动作。
func TestPER0035DisputeReturn(t *testing.T) {
	for _, state := range []string{"CHECK", "REOPEN"} {
		f, s, q := sampleSelf()
		f.facts.AnswerState, f.facts.CanRespond = state, true
		f.facts.Form.Stage = "SUPPLEMENT"
		f.facts.Plan = perstore.EntryPlan{Stage: "SUPPLEMENT", ReadOnly: true, Collect: perstore.IDPhoto}
		f.facts.Form.Content.Returns = map[string]data.FormReturn{"identity.photo": {Reason: 1, Edition: 2}, "name": {Reason: 2, Edition: 3, ReadOnly: true}}
		f.facts.Form.Content.Fields = map[string]data.FormValue{"identity.photo": {Ref: 4, Edition: 2}, "name": {Ref: 5, Edition: 3}}
		f.facts.Reasons = map[int64]string{1: "重新拍摄", 2: "核对现名"}
		// 原因仍保留，不能直接重认。
		view, err := s.Read(t.Context(), &ent.Tx{}, q.Token, q.Target.Case)
		require.NoError(t, err)
		require.Equal(t, []string{"SAVE"}, view.Actions)
		require.Equal(t, []string{"identity.photo"}, view.Allowed)
		require.Equal(t, "等待 HR 核实", view.Message)
		require.Equal(t, "重新拍摄", view.Reasons["identity.photo"])
		require.Empty(t, view.Confirm)
	}
}

// TestPER0035BlockedFact 只有已核实到岗的受阻单提示已报到。
func TestPER0035BlockedFact(t *testing.T) {
	for _, stage := range []string{"BLOCKED", "DATE_BLOCKED"} {
		for _, arrival := range []string{"", "ABSENT", "UNKNOWN", "REPORT"} {
			f, s, q := sampleSelf()
			f.facts.Form.Stage, f.facts.ArrivalState = stage, arrival
			v, err := s.Read(t.Context(), &ent.Tx{}, q.Token, q.Target.Case)
			require.NoError(t, err)
			require.NotEmpty(t, v.Message)
			// 实到以外不声称已报到。
			if arrival == "REPORT" {
				require.Contains(t, v.Message, "已报到")
			} else {
				require.NotContains(t, v.Message, "已报到")
			}
		}
	}
}

// TestPER0035PendingActions 代录审批中的页面与回应入口开放相同动作。
func TestPER0035PendingActions(t *testing.T) {
	f, _, _ := sampleSelf()
	f.facts.Form.Stage, f.facts.Form.Mode, f.facts.CanRespond = "PENDING", "PROXY", true
	view := SelfView{Stage: "PENDING"}
	view.responseActions(f.facts)
	require.ElementsMatch(t, []string{"CONFIRM", "DISPUTE"}, view.Actions)
}
