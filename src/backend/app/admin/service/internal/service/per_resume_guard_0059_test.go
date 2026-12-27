// 续办时必须重读原命令，原预检和已收进度均不能替代当前锁内结论。
package service

import (
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/perselect"
	"testing"
)

// TestPER0059ResumeGuard 明选已收的首人，原凭据缺失或被替换均须查证，不能扩选或重发。
func TestPER0059ResumeGuard(t *testing.T) {
	book := received59(t)
	p := previewRawHires(t, book, checkedHires)
	g := p.plan.Groups[0]
	sel := directory.ImportSelection{Snapshot: p.Snapshot(), Keys: []string{g.Key}}
	for _, attempt := range []string{"a" + g.Key[:16], "被换的尝试"} {
		again := previewRawHires(t, book, func(x HireIndex) {
			checkedHires(x)
			h := perselect.LineHistory{Group: g.Key, Digest: g.Unit.Digest, Attempt: attempt, State: "ACCEPTED", Count: 1}
			x.Index.History[g.Key] = perselect.PriorLine{Record: h, ID: 32}
		})
		// 锁内却显示查明未收，不得以此覆盖先前已收的证据。
		port := &fakeHires{}
		got, err := again.Confirm(t.Context(), p.plan.Basis.First, sel, port)
		if err != nil || len(got) != 1 || got[0].Key != g.Key || got[0].State != "VERIFY" || port.issues != 0 || port.opens != 0 {
			t.Fatal("不明前件未先查原尝试", got, err)
		}
	}
}
