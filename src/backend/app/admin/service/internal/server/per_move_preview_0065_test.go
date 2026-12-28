// 新版入职和异动须能从同一工作回查不同的核准原件，兼岗另计一份。
package server_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperbasis"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpereffect"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// TestPER0065MovePreview 实际到岗次日新增同店兼岗，按该工作原账套核算。
func TestPER0065MovePreview(t *testing.T) {
	a := beginMoveWithCatalog45(t, formalApplicant0037{}, func(items []object) []object {
		payrollRosterItems(slices.Clone(items))
		return moveCatalog7(items)
	})
	payrollRosterGrant(t, a.fixture, payrollReaderID(t, a.approvalEnv), a.book.TimeZone)
	a.post7(t, 4001, true)
	a.assignment7(t, false)
	a.nextDayStart7(t)
	a.apply7(t, a.part7(t, true))
	// 分别核验主职和独立占用的新段，再从正式入口核预览。
	a.verifyBasis65(t, a.segment7("PRIMARY"), "DIRECT")
	part := a.segment7("PART_TIME")
	a.verifyBasis65(t, part, "MOVE")
	a.previewPart65(t, part)
}

// verifyBasis65 只在内存副本上试换版本、工作与原件，不改写实际依据。
func (a *formalMove7) verifyBasis65(t *testing.T, s *ent.HcmPerSegment, schema string) {
	t.Helper()
	rows := a.db.Client.HcmPerBasis.Query().Where(hcmperbasis.SegmentID(s.ID), hcmperbasis.ReplacedByIsNil()).AllX(a.ctx)
	require.NotEmpty(t, rows)
	for _, r := range rows {
		require.Equal(t, schema, r.ProofSchema)
	}
	require.NoError(t, perstore.CheckPayrollBasis(a.job, s, rows))
	// 换原单或换段即使重算了摘要也必须封闭。
	for k, v := range (object{"segmentId": s.ID + 1, "revisionId": s.RevisionID + 1, "schema": "LEGACY", "proofVersion": 2, "jobNo": "other"}) {
		require.Error(t, perstore.CheckPayrollBasis(a.job, s, changedProof65(t, rows, k, v)), k)
	}
	a.rejectMixed65(t, s, rows)
	a.checkCurrentSources65(t, s, rows)
	rejectUnknown65(t, a.job, s, rows)
}

// changedProof65 同时重算全组，避免单行摘要差异掩盖引用错绑。
func changedProof65(t *testing.T, rows []*ent.HcmPerBasis, key string, value any) []*ent.HcmPerBasis {
	t.Helper()
	var result []*ent.HcmPerBasis
	for _, r := range rows {
		var body object
		ensure(t, json.Unmarshal(r.Facts, &body))
		clone := *r
		body[key] = value
		clone.Facts, clone.Digest = digestSpec(t, body)
		result = append(result, &clone)
	}
	return result
}

// previewPart65 计薪行须保留兼岗自己的段号和份额，预检不能产生签发记录。
func (a *formalMove7) previewPart65(t *testing.T, part *ent.HcmPerSegment) {
	t.Helper()
	q := object{"bookId": fmt.Sprint(a.book.ID), "company": a.job.EmployerKey, "payGroup": part.PayGroup, "month": part.ValidFrom.Format("2006-01")}
	before := payrollWriteCounts(t, a.approvalEnv)
	reply := payrollPreview(t, a.reader, q, 200)
	require.Equal(t, before, payrollWriteCounts(t, a.approvalEnv))
	require.Empty(t, reply["issues"])
	require.Equal(t, true, reply["eligible"])
	// 以实际任职段匹配，不以预览总行数代替工作归属。
	var found int
	for _, raw := range reply["items"].([]any) {
		row := raw.(object)
		if row["segmentNo"] == part.SegmentNo {
			require.Equal(t, a.job.EmploymentNo, row["employmentNo"])
			require.Equal(t, part.Fte, row["fte"])
			require.NotEqual(t, true, row["nonPayable"])
			found++
		}
	}
	require.Equal(t, 1, found)
}

// checkCurrentSources65 以真实查询结果校验同版回执，改动来源引用不能借用同一批准。
func (a *formalMove7) checkCurrentSources65(t *testing.T, s *ent.HcmPerSegment, rows []*ent.HcmPerBasis) {
	t.Helper()
	db := a.db.Client
	effects := db.HcmPerEffect.Query().Where(hcmpereffect.RevisionID(s.RevisionID)).AllX(a.ctx)
	sources, err := perstore.LoadCurrentPayroll(a.ctx, db, s.TenantID, rows)
	require.NoError(t, err)
	require.True(t, sources.Matches(rows, effects))
	require.False(t, sources.Matches(rows, nil))
	// 对调来源版本、核准政策、派出段或亲验，重算摘要也不应通过。
	changes := object{"claimVersion": "99999", "policyId": 0}
	if s.Kind == "PRIMARY" {
		changes["attendance"] = "999999"
	} else {
		changes["priorSegmentId"] = s.ID
	}
	for k, v := range changes {
		require.False(t, sources.Matches(changedProof65(t, rows, k, v), effects), k)
	}
}

// rejectMixed65 只替换一行的核准内容，即使整段身份相符也不能拼接。
func (a *formalMove7) rejectMixed65(t *testing.T, s *ent.HcmPerSegment, rows []*ent.HcmPerBasis) {
	t.Helper()
	key := "attendance"
	if s.Kind == "PART_TIME" {
		key = "owner"
	}
	replaced := slices.Clone(rows)
	replaced[1] = changedProof65(t, rows[1:2], key, "999999")[0]
	require.Error(t, perstore.CheckPayrollBasis(a.job, s, replaced))
	// 原岗实占不得改成无依据的免占。
	copy := *s
	copy.SeatExempt = true
	require.Error(t, perstore.CheckPayrollBasis(a.job, &copy, rows))
}
