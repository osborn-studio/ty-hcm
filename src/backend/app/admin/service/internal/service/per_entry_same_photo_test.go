// 同一张材料只开放一个重拍动作，两个核验项的退回理由都应可见。
package service

import (
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/perstore"
	"testing"
)

// TestPER0025PhotoReasons 只汇总该照片的退回原因，缺任一说明时不能静默省略。
func TestPER0025PhotoReasons(t *testing.T) {
	f := EntryFacts{Plan: perstore.EntryPlan{Stage: "SUPPLEMENT", Collect: perstore.CardPhoto}}
	f.Form = data.EntryForm{Mode: "SELF", Stage: f.Plan.Stage, Writable: true, Allowed: []string{"bank.photo"}}
	f.Form.Content.Returns = map[string]data.FormReturn{"bank.photo": {Reason: 1, More: []int64{2}, Edition: 1}}
	f.Reasons = map[int64]string{1: "卡号反光", 2: "请核实持卡人", 3: "内部意见"}
	v, err := f.view()
	require.NoError(t, err)
	require.Equal(t, []string{"bank.photo"}, v.Allowed)
	require.Equal(t, map[string]string{"bank.photo": "卡号反光\n请核实持卡人"}, v.Reasons)
	delete(f.Reasons, 2)
	_, err = f.view()
	require.Error(t, err)
}
