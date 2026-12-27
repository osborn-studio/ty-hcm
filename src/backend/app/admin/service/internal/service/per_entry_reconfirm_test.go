// 在用资料变更时本人只确认当前版本，不显示审批和其他公司的办理事由。
package service

import (
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/perstore"
	"testing"
)

// TestPER0025ConfirmAction 对未开放编辑的整卡展示当前版确认，保留异议，不能空保存。
func TestPER0025ConfirmAction(t *testing.T) {
	f := EntryFacts{CanRespond: true, Plan: perstore.EntryPlan{Stage: "SUPPLEMENT", ReadOnly: true, Reconfirm: true}}
	f.Form = data.EntryForm{Mode: "SELF", Writable: true, Stage: f.Plan.Stage}
	f.Form.Content.Fields = map[string]data.FormValue{"bank.number": {Ref: 10, Edition: 3, Source: "SHARED"}}
	f.Form.Content.Returns = map[string]data.FormReturn{"bank.number": {Edition: 3, ReadOnly: true}}
	v, err := f.view()
	require.NoError(t, err)
	require.Empty(t, v.Allowed)
	require.Equal(t, map[string]int64{"bank.number": 3}, v.Confirm)
	require.ElementsMatch(t, []string{"SUPPLEMENT", "DISPUTE"}, v.Actions)
	// 旧版和没有对应共享依据的免原因项都不能借机通过。
	require.False(t, f.reconfirmed(EntryEdit{Confirm: map[string]int64{"bank.number": 2}}))
	require.True(t, f.reconfirmed(EntryEdit{Confirm: v.Confirm}))
	f.Form.Content.Fields["bank.number"] = data.FormValue{Ref: 10, Edition: 3, Source: "SELF"}
	_, err = f.view()
	require.Error(t, err)
}
