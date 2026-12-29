// 图 35 复用核准模板和实际双人核对，验证用工安排和免占依据。
package server_test

import (
	"encoding/base64"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperterm"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/perstore"
	"testing"
	"time"
)

// changeOpeningRows 按原列顺序修改合成名单。
func changeOpeningRows(t *testing.T, file string, edit func([][]string)) string {
	t.Helper()
	raw, err := base64.StdEncoding.DecodeString(file)
	require.NoError(t, err)
	sheets, err := perfile.ReadWorkbook(raw)
	require.NoError(t, err)
	edit(sheets[0].Rows[1:])
	raw, err = perfile.Workbook(sheets)
	require.NoError(t, err)
	return base64.StdEncoding.EncodeToString(raw)
}

// TestPERPage0004OpeningRelations 四种用工均能录入，劳务也能选择占编。
func TestPERPage0004OpeningRelations(t *testing.T) {
	x := startFormal0037(t)
	openingGrant60(t, x)
	file := openingFile60(t, x)
	for _, name := range []string{"全职", "兼职工", "实习", "劳务"} {
		q := openingRequest60("rule-HISTORY", changeOpeningRows(t, file, func(rows [][]string) { rows[0][9] = name }))
		require.Equal(t, "ELIGIBLE", x.reader.call(t, openingPath60+"preview", q, 200)["state"], name)
	}
	// 实习采用后实际雇佣和算薪依据都应为实习。
	sent := submitSupplement60(t, x, changeOpeningRows(t, file, func(rows [][]string) { rows[0][9] = "实习" }))
	reviewSupplement60(t, x, sent)
	verifyOpeningTerms(t, x, "INTERN")
}

// verifyOpeningTerms 按生产算薪入口回验任职、用工、核准来源和免占。
func verifyOpeningTerms(t *testing.T, x *formal0037, kind string) {
	db, ctx := x.db.Client, x.ctx
	job := db.HcmPerEmployment.Query().OnlyX(ctx)
	require.Equal(t, kind, job.RelationKind)
	seg := db.HcmPerSegment.Query().OnlyX(ctx)
	basis := db.HcmPerBasis.Query().AllX(ctx)
	require.NoError(t, perstore.CheckPayrollBasis(job, seg, basis))
	sources, err := perstore.LoadOpeningPayroll(ctx, db, 1, basis)
	require.NoError(t, err)
	require.True(t, sources.Matches(basis, db.HcmPerEffect.Query().AllX(ctx)))
	// 免占说明的引用不可调换。
	if seg.SeatExempt {
		require.NotNil(t, seg.ExemptRef)
		require.True(t, perstore.ExemptBasis(seg, basis))
		checkOpeningReason(t, x, *seg.ExemptRef)
		require.Equal(t, "EXEMPT_REASON", db.HcmPerSecret.GetX(ctx, *seg.ExemptRef).Item)
		*seg.ExemptRef++
		require.Error(t, perstore.CheckPayrollBasis(job, seg, basis))
	}
}

// TestPERPage0004OpeningExempt 主岗额度用尽也能录入劳务免占，核对原文后不争席位。
func TestPERPage0004OpeningExempt(t *testing.T) {
	limit := int64(1)
	x := startFormalWith0037(t, formalOptions0037{Limit: &limit})
	openingGrant60(t, x)
	row := openingNameRow60("合成劳务", "0010", "000100")
	row[9], row[18], row[19] = "劳务", "否", "劳务人员"
	q := pageOpeningFile(t, x, row)
	out := x.reader.call(t, openingPath60+"preview", q, 200)
	require.Equal(t, float64(2), out["eligible"])
	// 两行都改为免占后，仅送核第一人，验证原件与任职引用。
	file := changeOpeningRows(t, q["content"].(string), func(rows [][]string) { rows[0][9], rows[0][18], rows[0][19] = "劳务", "否", "劳务人员" })
	q = openingRequest60("rule-HISTORY", file)
	q["snapshot"] = x.reader.call(t, openingPath60+"preview", q, 200)["snapshot"]
	q["firstRow"] = 2
	sent := x.reader.call(t, openingPath60+"submit", q, 200)
	verifyOpeningExempt(t, x, sent)
}

// verifyOpeningExempt 核对时按公司显示免占说明，采用后仅留密封依据。
func verifyOpeningExempt(t *testing.T, x *formal0037, sent object) {
	ask := object{"objectId": "a", "batchKey": sent["batchKey"], "page": 1, "size": 1}
	item := x.checker.call(t, openingPath60+"detail", ask, 200)["items"].([]any)[0].(object)
	fields := item["rows"].([]any)[0].(object)["fields"].(object)
	require.Equal(t, "否", fields["balance"])
	require.Equal(t, "劳务人员", fields["exemptReason"])
	reviewSupplement60(t, x, sent)
	require.True(t, x.db.Client.HcmPerSegment.Query().OnlyX(x.ctx).SeatExempt)
	require.Zero(t, x.db.Client.HcmPerSeat.Query().CountX(x.ctx))
	verifyOpeningTerms(t, x, "LABOR")
}

// TestPERPage0004OpeningInvalid 免占资格、原因、状态和试用日期逐行给出改法。
func TestPERPage0004OpeningInvalid(t *testing.T) {
	x := startFormal0037(t)
	openingGrant60(t, x)
	file := openingFile60(t, x)
	for _, change := range []map[int]string{{9: "兼职工", 18: "否", 19: "兼职"}, {9: "劳务", 18: "否"}, {15: "试用期"}, {16: "2019-01-01", 17: ""}} {
		q := openingRequest60("rule-HISTORY", changeOpeningRows(t, file, func(rows [][]string) {
			for col, val := range change {
				rows[0][col] = val
			}
		}))
		// 校验问题描述可用于修正原表。
		out := x.reader.call(t, openingPath60+"preview", q, 200)
		require.Equal(t, "INVALID", out["state"])
		fix := out["issues"].([]any)[0].(object)["fix"]
		require.NotEmpty(t, fix)
		if change[18] == "否" {
			require.Contains(t, fix, "劳务")
		}
	}
}

// TestPERPage0004OpeningTrial 启用日仍在试用的人员要保留试用提醒，过往试用可填正式。
func TestPERPage0004OpeningTrial(t *testing.T) {
	x := startFormal0037(t)
	openingGrant60(t, x)
	file := openingFile60(t, x)
	for _, test := range [][3]string{{"2020-02-01", "正式", "ELIGIBLE"}, {x.day, "正式", "INVALID"}, {x.day, "试用期", "ELIGIBLE"}} {
		raw := changeOpeningRows(t, file, func(rows [][]string) { rows[0][15], rows[0][16], rows[0][17] = test[1], test[0], "" })
		q := openingRequest60("rule-HISTORY", raw)
		require.Equal(t, test[2], x.reader.call(t, openingPath60+"preview", q, 200)["state"])
		file = raw
	}
	// 核准后的试用提醒按首个失效日记录。
	reviewSupplement60(t, x, submitSupplement60(t, x, file))
	status := x.db.Client.HcmPerTerm.Query().Where(hcmperterm.Axis("STATUS")).OnlyX(x.ctx)
	require.Equal(t, "PROBATION", status.ValueKey)
	require.Equal(t, x.day, status.PlannedUntil.AddDate(0, 0, -1).Format(time.DateOnly))
}

// checkOpeningReason 异动与离职按本人和用途复核密封说明，不能借用原工作簿。
func checkOpeningReason(t *testing.T, x *formal0037, ref int64) {
	ctx := perstore.WithEnterpriseVault(x.ctx, x.keys)
	tx, err := x.db.Client.Tx(ctx)
	require.NoError(t, err)
	job := tx.HcmPerEmployment.Query().OnlyX(ctx)
	proofs, err := perstore.ExemptionReasons(ctx, tx, job, []int64{ref})
	require.NoError(t, tx.Rollback())
	require.NoError(t, err)
	require.Len(t, proofs, 1)
}
