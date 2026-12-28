// 改期预览总装只消费锁内事实和现有判定层。
package service

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// TestPER0041PreviewAssembly 锁内版本、经办资格和新增日期间共同决定预览。
func TestPER0041PreviewAssembly(t *testing.T) {
	day := time.Date(2028, 2, 28, 0, 0, 0, 0, time.UTC)
	root := &data.RescheduleRoot{Doc: &ent.HcmPerDocket{TenantID: 1, BookID: 2, CaseID: 3, RevisionID: 4, OrgID: 5,
		CompanyKey: "C", SubjectKey: "person", Stage: "ARRIVAL", Version: 6, EffectiveOn: &day},
		Rev: &ent.HcmRevision{ID: 4}, Exec: &ent.HcmExecution{ID: 7, State: "READY"}, Instr: &ent.HcmPerInstruction{Generation: 2, EffectiveDay: day}}
	work := &directory.RescheduleWork{Root: root, Actor: flow.Actor{MemberID: 2, BindingID: 3, PersonKey: "clerk"}, Epoch: 4,
		Authority: "authority", Handle: true, Role: "HR", Zone: "Asia/Shanghai", Now: day.Add(time.Hour), Aliases: map[string]string{},
		Employment: "FULL", NoProbation: true, State: directory.VerifyState{Stage: "ARRIVAL", Mode: "SELF", Version: 6,
			Start: "2028-02-28", DuplicateClear: true, Owner: directory.VerifyOwner{Member: 2, Binding: 3, Epoch: 4, Actor: "clerk"},
			Generations: map[string]int32{"identity.expiry": 1}, Results: []directory.VerifyConclusion{{Item: "identity.expiry", Generation: 1, Pass: true, Verdict: "CURRENT", State: "PASSED"}}},
		Vacancy: func(orgfacts.Period) ([]string, bool) { return nil, true }}
	got := proposeReschedule(work, "2028-02-26")
	require.Equal(t, "PLAN", got.Action)
	require.Equal(t, orgfacts.Period{From: "2028-02-26", Until: "2028-02-28"}, got.Extra)
}
