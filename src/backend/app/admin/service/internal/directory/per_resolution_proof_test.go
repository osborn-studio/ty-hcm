// 合拆临时核证不保存新原件。验证缺原件和核对标记缺失时的补强要求。
package directory

import (
	"github.com/stretchr/testify/require"
	"testing"
)

// absentFiles 申请人提供两边独立名册和经历证明。
func absentFiles() ResolutionReview {
	k := resolutionSample()
	k.Selected = 0
	for _, r := range []*ResolutionFile{&k.From, &k.To} {
		r.Use, r.Document, r.Authorized, r.Viewed, r.Correct, r.CurrentID = "PURGED", 0, false, false, false, false
		r.Register, r.History = true, true
	}
	return k
}

// TestPER0029Proof 原件缺失或仅为欠薪暂留时，两份均核对，临时输入立即清空。
func TestPER0029Proof(t *testing.T) {
	for _, use := range []string{"PURGED", "NEVER", "SEALED", "SETTLEMENT_ONLY"} {
		k := absentFiles()
		k.From.Use = use
		raw := []byte("synthetic")
		var checked []int64
		// 核两份标记后检查临时输入已清空。
		result := k.VerifyInPerson(raw, func(id int64, v []byte) string {
			checked = append(checked, id)
			require.Equal(t, "synthetic", string(v))
			return "MATCH"
		})
		require.Equal(t, []int64{12, 11}, checked)
		require.Equal(t, make([]byte, len(raw)), raw)
		require.Equal(t, "READY", result.State)
		require.True(t, result.MissingID)
	}
}

// TestPER0029Missing 标记不符须补能说明差异的新证明，缺一份或审批人未核实就停止。
func TestPER0029Missing(t *testing.T) {
	k := absentFiles()
	verify := func() string { return k.VerifyInPerson([]byte("sample"), missingMarker).State }
	require.Equal(t, "RETURN", verify())
	k.From.LinkProof = true
	require.Equal(t, "READY", verify())
	// 证件变更还须单独的变更依据。
	k.From.Changed = true
	require.Equal(t, "RETURN", verify())
	k.From.ChangeProof = true
	require.Equal(t, "READY", verify())
	k.To.Confirmed = false
	require.Equal(t, "RETURN", verify())
	k.To.Confirmed = true
	k.To.Register = false
	require.Equal(t, "RETURN", verify())
}

// missingMarker 其中一方未保留核对标记。
func missingMarker(id int64, _ []byte) string {
	if id == 12 {
		return "MISSING"
	}
	return "MATCH"
}

// TestPER0029Single 一份可用只选正确原号，拒绝用临时证据绕过无查看权。
func TestPER0029Single(t *testing.T) {
	k := resolutionSample()
	k.To.Use = "PURGED"
	k.To.Register, k.To.History, k.From.Register, k.From.History = true, true, true, true
	probe := func(int64, []byte) string { return "MATCH" }
	require.Equal(t, "READY", k.VerifyInPerson([]byte("sample"), probe).State)
	k.Selected = 31
	require.Equal(t, "VERIFY", k.VerifyInPerson([]byte("sample"), probe).State)
	k.From.Authorized = false
	raw := []byte("sample")
	p := k.VerifyInPerson(raw, func(int64, []byte) string { t.Fatal("转办前不得取标记"); return "" })
	require.Equal(t, "TRANSFER", p.State)
	require.Equal(t, make([]byte, len(raw)), raw)
}
