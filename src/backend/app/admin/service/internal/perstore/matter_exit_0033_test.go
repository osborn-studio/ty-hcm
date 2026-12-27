// 离职用最后工作日标记在办日期，首个不在册日和支援末日不得互换。
package perstore

import (
	"errors"
	"testing"

	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
)

// TestPER0033ExitDates 登记离职的生效日必须恰为工作末日的下一天。
func TestPER0033ExitDates(t *testing.T) {
	m := per.Matter{Company: "A", Kind: "EXIT", Stage: "APPROVED"}
	m.Period.From = "2028-03-01"
	p := &TermProof{Company: "A", Axis: "EXIT", Day: m.Period.From, Last: "2028-02-29"}
	v := matterPayload{Term: p}
	got, err := v.termMatter(m)
	if err != nil || got.Kind != "EXIT" || got.Period.From != p.Last {
		t.Fatal("合法闰日离职未识别", err)
	}
	// 缺失、无效、相差两日及重合均拒绝，不能把异常日期解释成无期工作。
	for _, day := range []string{"", "2028-02-30", "2028-02-28", p.Day} {
		p.Last = day
		if _, err := v.termMatter(m); !errors.Is(err, flow.ErrConflict) {
			t.Fatal("接受错误离职末日", day, err)
		}
	}
}
