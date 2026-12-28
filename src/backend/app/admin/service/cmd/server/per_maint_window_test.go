// 预演和执行都应在接触旧件前识别整个清单中失效的签发窗口。
package main

import (
	"encoding/json"
	"path/filepath"
	"testing"
	"time"
)

// TestMaintConversionWindow 在第二件上制造有效签名但不允许迁出的窗口。
func TestMaintConversionWindow(t *testing.T) {
	cases := map[string]func(*conversionInput){
		"过期":   func(in *conversionInput) { in.Expires = time.Now().Add(-time.Minute).Unix() },
		"目标库":  func(in *conversionInput) { in.Database += "_other" },
		"目标模式": func(in *conversionInput) { in.Schema += "_other" },
		"未冻结":  func(in *conversionInput) { in.Fence.Frozen = false },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			state := newG1Resume(t)
			second := state.base.transferInput.Items[1].Conversion
			change(&second)
			// 替换后重新签名，排除验签本身导致拒绝的可能。
			state.base.transferInput.Items[1] = signConversion(t, second, state.base.private)
			state.assertWindowRefusal(t, "")
			state.assertWindowRefusal(t, "1")
		})
	}
}

// assertWindowRefusal 第二件应在回执中按原清单序号列出，第一件也不得写入。
func (state g1ResumeState) assertWindowRefusal(t *testing.T, execute string) {
	t.Helper()
	s := state.base
	state.env["PLAT_PER_MAINT_EXECUTE"] = execute
	out, err := s.call(runConversionTransfer, s.transferInput, state.env)
	var receipt struct {
		Rejected []struct {
			Position int    `json:"position"` // 从一开始的清单序号。
			Reason   string `json:"reason"`   // 固定拒绝原因。
		} `json:"rejected"` // 拒绝清单。
	}
	if err == nil || json.Unmarshal([]byte(out), &receipt) != nil || len(receipt.Rejected) != 1 ||
		receipt.Rejected[0].Position != 2 || receipt.Rejected[0].Reason != "WINDOW" {
		t.Errorf("执行开关 %q 未指出第二件窗口无效", execute)
	}
	state.assertUntouched(t)
}

// assertUntouched 检查两件原文件、密文和两级历史均保持原状。
func (state g1ResumeState) assertUntouched(t *testing.T) {
	t.Helper()
	s := state.base
	if !fileExists(filepath.Join(s.root, state.keyA)) || !fileExists(filepath.Join(s.root, state.keyB)) ||
		countTable(t, s.f, "hcm_per_archive_map") != 0 || countTable(t, s.f, "hcm_per_secret") != 0 ||
		countEvents(t, s.f, maintConversionRequestAction) != 0 || countEvents(t, s.f, maintConversionTransferAction) != 0 {
		t.Fatal("整单拒绝前已迁出旧件或写入历史")
	}
}
