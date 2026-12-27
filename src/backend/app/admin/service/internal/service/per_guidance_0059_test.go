// 下载工作簿按原行区分返聘、已收登记和仍需核实的本人，不给出受限列。
package service

import (
	"strings"
	"testing"

	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/perselect"
)

// TestPER0059Guidance 核对实际问题清单的每个改法。
func TestPER0059Guidance(t *testing.T) {
	p := previewHires(t, hireSheet(t), func(x HireIndex) {
		checkedHires(x)
		a, b := x.Matches[2], x.Matches[3]
		a.Decision, a.Original, b.Decision = "ORIGINAL", "0008", "REHIRE"
		x.Matches[2], x.Matches[3] = a, b
	})
	checkGuide59(t, p, []string{"ORIGINAL", "REHIRE"})
	pending := previewHires(t, hireSheet(t), func(HireIndex) {})
	checkGuide59(t, pending, []string{"VERIFY", "VERIFY"})
}

// checkGuide59 验证报告只留位置和枚举，三种指引互不混用。
func checkGuide59(t *testing.T, p HirePreview, want []string) {
	t.Helper()
	book, err := perfile.ReadWorkbook(p.Report())
	if err != nil || len(book) != 1 || len(book[0].Rows) != len(want)+1 {
		t.Fatal("问题清单行数", err)
	}
	hints := map[string]string{"ORIGINAL": "查原单", "REHIRE": "重新入职", "VERIFY": "核实本人"}
	// 按原行逐一核对下载清单中的改法，不仅检查预检状态。
	for i, code := range want {
		row := book[0].Rows[i+1]
		if len(row) != 4 || row[2] != code || !strings.Contains(row[3], hints[code]) {
			t.Fatal("清单指引不符", code, row)
		}
		for k, tip := range hints {
			if k != code && strings.Contains(row[3], tip) {
				t.Fatal("混合了其他指引", row)
			}
		}
	}
}

// TestPER0059ChangedReport 已受理的登记改内容后也是查原单，不只是页面提示。
func TestPER0059ChangedReport(t *testing.T) {
	book := hireSheet(t)
	first := previewHires(t, book, checkedHires)
	g := first.plan.Groups[0]
	book[0].Rows[g.Unit.Lines[0].Row-1][8] = "11.00"
	p := previewHires(t, book, func(x HireIndex) {
		checkedHires(x)
		h := perselect.LineHistory{Group: g.Key, Digest: g.Unit.Digest, State: "ACCEPTED", Attempt: "原尝试", Count: 1}
		x.Index.History[g.Key] = perselect.PriorLine{Record: h, ID: 1}
	})
	checkGuide59(t, p, []string{"ORIGINAL"})
}
