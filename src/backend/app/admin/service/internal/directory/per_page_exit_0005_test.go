// 离职审批前和执行后两批办结事项不重叠。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// TestPERPage0005ExitTotals 已确认项无需生成跟进件，后补办结应另行累计。
func TestPERPage0005ExitTotals(t *testing.T) {
	a := &approvalTicket{pool: &personnelTaskPool{}}
	a.body.Term = &perstore.TermProof{Items: []perstore.ExitItem{
		{Kind: "CUSTOM", State: "CONFIRMED"}, {Kind: "CUSTOM", State: "PENDING"}, {Kind: "SYSTEM", State: "CONFIRMED"},
	}}
	p := pageTicket{t: a, row: &api.PersonnelPageRow{}, duty: "handle"}
	p.showHandover(exitResult{closed: 1})
	require.Nil(t, p.row.Handover)
	// 使用同版的字段授权后，未生成的系统结算项不计入自填交接。
	a.pool.fields.Matrix = per.FieldMatrix{"handle": {"handover": "read"}}
	p.showHandover(exitResult{closed: 0})
	require.Equal(t, "1/2", p.row.GetHandover())
	p.showHandover(exitResult{closed: 1})
	require.Equal(t, "2/2", p.row.GetHandover())
}

// TestPER58LockedInterval 只有实到与计划为同一天，才能断言锁的是实到日。
func TestPER58LockedInterval(t *testing.T) {
	day := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	expected := day.AddDate(0, 0, 2)
	row := &ent.HcmPerArrival{Kind: "REPORT", ActualDay: &day}
	p := pageTicket{doc: &ent.HcmPerDocket{Kind: "ENTRY", EffectiveOn: &expected}, t: &approvalTicket{ticket: &ticket{}}, item: &api.WorkItem{Issue: "PER_PERIOD_LOCK", Execution: "BLOCKED"}}
	p.arrivalFacts([]*ent.HcmPerArrival{row})
	kind, msg := p.blockedKind()
	require.Equal(t, "ARRIVAL_LOCK", kind)
	require.Equal(t, "改期涉及的期间已锁定，请核实报到和查验依据", msg)
	// 同日沿用原有明确提示。
	p.differentArrivalDay = false
	row.ActualDay = &expected
	p.arrivalFacts([]*ent.HcmPerArrival{row})
	require.Equal(t, "实际到岗日所在期间已锁定，请核实报到和查验依据", p.entryLockReason())
}
