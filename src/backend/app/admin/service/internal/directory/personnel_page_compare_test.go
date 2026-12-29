// 审批投影的核验状态、独立字段授权和逐期间缺额。
package directory

import (
	"testing"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// TestPERPage0003CompareCard 核验未完成或权限关闭时不暴露银行卡字段。
func TestPERPage0003CompareCard(t *testing.T) {
	c := comparison{base: per.InitialFieldMatrix(), detail: &api.PersonnelComparison{}}
	v := exitReview{recovery: &perstore.ExitRecovery{}}
	c.showRecovery(&v)
	if c.detail.CardCheck != nil {
		t.Fatal("未核验时不应显示银行卡字段")
	}
	v.recovery.Card = 7321
	c.showRecovery(&v)
	if c.detail.GetCardCheck() != "已核验" {
		t.Fatal("已核验的卡只显示核验结论")
	}
	// 关闭核验列也不能旁路显示。
	c.base["approvalView"]["verification"] = "none"
	c.detail = &api.PersonnelComparison{}
	c.showRecovery(&v)
	if c.detail.CardCheck != nil {
		t.Fatal("核验结果越权")
	}
}

// TestPERPage0003CompareShortage 首日可用不代表整段有余量，隐藏余额时整组省略。
func TestPERPage0003CompareShortage(t *testing.T) {
	span := orgfacts.Period{From: "2027-01-01", Until: "2027-01-04"}
	need := per.SeatNeed{Job: "added", Kind: "PRIMARY", Quota: "q", Period: span, FTE: "1"}
	p := comparePost{fields: per.InitialFieldMatrix(), row: &api.PersonnelComparePost{}, need: need, change: "ADD"}
	l := compareLedger{scopes: map[string]perstore.SeatScope{}, limits: []per.SeatLimit{{Quota: "q", Period: span, Limit: 1, Version: 1}}}
	l.parts = []per.SeatPart{{Job: "occupied", Quota: "q", Unit: 1, Period: orgfacts.Period{From: "2027-01-03"}}}
	l.held = []bool{false}
	l.collect([]*comparePost{&p})
	if err := l.project(&p, span.From); err != nil || p.row.GetAvailable() != 1 || p.row.GetShortage() != 1 {
		t.Fatal("后续缺额必须按送审期间计算")
	}
	// 缺少余额权限时，不能返回零或编制增减。
	p.fields["approvalView"]["balance"] = "none"
	p.row = &api.PersonnelComparePost{}
	l.collect([]*comparePost{&p})
	if err := l.project(&p, span.From); err != nil || p.row.Shortage != nil || p.row.Available != nil || p.row.Change != nil {
		t.Fatal("余额未整体裁剪")
	}
}
