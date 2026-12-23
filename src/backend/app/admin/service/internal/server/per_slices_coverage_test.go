// 工资预览的补充边界：合法的职责依据换版只拆输出行，主核算映射月中断缺时不得把前半月当完整月。
package server_test

import (
	"fmt"
	// 以下依赖用于回读职责依据、任职段和主核算映射。
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmbookorg"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperbasis"
	"go-wind-admin/pkg/entgo/viewer"
	"maps"
	"testing"
	"time"
)

// TestPERSlicesCoverage 以入职次月覆盖两个补充边界：同一职责在十六日换版只拆输出行，主核算映射在十六日中断缺时不可采用。
func TestPERSlicesCoverage(t *testing.T) {
	t.Run("职责依据十六日换版", testCoverageDutyVersion)
	t.Run("主核算映射十六日中断缺", testCoverageMappingGap)
}

// testCoverageDutyVersion 同一段同一职责换版前后，人员、雇佣、段和计薪份额不变，只从一行拆为两行。
func testCoverageDutyVersion(t *testing.T) {
	a, spec := livePayrollRoster(t)
	q, month := coverageMonth(t, spec)
	source := coverageNextSource(t, a, spec, month)
	// 换版前次月只有一行覆盖整月。
	requireCoverageWhole(t, source, payrollPreview(t, a.reader, q, 200))
	day := coverageDay(t, month, 16)
	original := splitCoverageDuty(t, a, day)
	requireCoverageDuty(t, a, original, day)
	requireCoverageSplit(t, source, payrollPreview(t, a.reader, q, 200))
}

// testCoverageMappingGap 门店主核算映射截止到十六日且无后继时，只露获权前半月并给出不可采用结论，旧快照失效。
func testCoverageMappingGap(t *testing.T) {
	a, spec := livePayrollRoster(t)
	q, month := coverageMonth(t, spec)
	source := coverageNextSource(t, a, spec, month)
	// 中断前次月是可采用的一整月，此时签发的快照在中断后不得继续使用。
	before := payrollPreview(t, a.reader, q, 200)
	requireCoverageWhole(t, source, before)
	cutCoverageMapping(t, a, coverageLocalDay(t, a, coverageDay(t, month, 16)))
	q["snapshot"] = before["snapshot"]
	payrollPreview(t, a.reader, q, 409)
	delete(q, "snapshot")
	requireCoverageGap(t, source, payrollPreview(t, a.reader, q, 200))
}

// coverageMonth 取入职次月的请求和月份；月末入职时该月的月内片仍覆盖整月。
func coverageMonth(t *testing.T, spec object) (object, string) {
	t.Helper()
	q := payrollNextMonthQuery(t, spec)
	return q, q["month"].(string)
}

// coverageDay 给出查询月份第 day 日的 UTC 零点；依据业务日按纯日期存储，不做时区换算。
func coverageDay(t *testing.T, month string, day int) time.Time {
	t.Helper()
	date, err := time.Parse(time.DateOnly, fmt.Sprintf("%s-%02d", month, day))
	ensure(t, err)
	return date
}

// coverageLocalDay 把业务日换算为账套业务时区的当地零点；映射截止是真实时刻，不含当天。
func coverageLocalDay(t *testing.T, a *approvalEnv, day time.Time) time.Time {
	t.Helper()
	loc, err := time.LoadLocation(a.book.TimeZone)
	ensure(t, err)
	local, err := time.ParseInLocation(time.DateOnly, day.Format(time.DateOnly), loc)
	ensure(t, err)
	return local
}

// coverageNextSource 在真实来源期望上只把月内片改为入职次月整月，实际段首末日和其余字段保持不变。
func coverageNextSource(t *testing.T, a *approvalEnv, spec object, month string) object {
	t.Helper()
	source := payrollSource(t, a, spec)
	source["monthFirst"], source["monthLast"] = month+"-01", payrollMonthEnd(t, month)
	return source
}

// coveragePiece 给出一个月内片的逐字段期望：月内首末日落在指定日，实际段首末日和其余来源不变。
func coveragePiece(source object, first, last string) object {
	want := maps.Clone(source)
	month := source["monthFirst"].(string)[:7]
	want["monthFirst"], want["monthLast"] = month+"-"+first, month+"-"+last
	return want
}

// requireCoverageWhole 变化前的次月预览恰有一行覆盖整月，人员、雇佣、段、份额和行数各为一且可采用。
func requireCoverageWhole(t *testing.T, source, reply object) {
	t.Helper()
	checkCoverageRow(t, source, oneRoster(t, reply))
	requireCoverageCounts(t, reply, 1)
	// 整月资料完整且由当前账套主核算时才可采用，且不得携带问题。
	if reply["eligible"] != true || sizeOf(reply["issues"]) != 0 {
		t.Fatal("变化前的次月整月未标记可采用", reply["eligible"], reply["issues"])
	}
	requireCoverageSnapshot(t, reply)
}

// requireCoverageCounts 人员、雇佣、段和计薪份额各为一，输出行数等于可见行数，隐藏片不进入任何计数。
func requireCoverageCounts(t *testing.T, reply object, rows int) {
	t.Helper()
	for _, key := range []string{"people", "employments", "segments", "payable"} {
		if reply[key] != float64(1) {
			t.Fatal("人员、雇佣、任职段或计薪份额偏离单份真实雇佣", key, reply[key])
		}
	}
	if reply["rows"] != float64(rows) || sizeOf(reply["items"]) != rows {
		t.Fatal("输出行数与可见行数不一致", reply["rows"], sizeOf(reply["items"]))
	}
}

// checkCoverageRow 一行须与期望逐字段一致、只含约定字段，并携带受控的小写十六进制摘要。
func checkCoverageRow(t *testing.T, source, row object) {
	t.Helper()
	checkPayrollSourceFields(t, row, source)
	checkPayrollRowKeys(t, row, source)
	requirePayrollRowDigest(t, row)
}

// checkCoveragePiece 月内片须与整月来源只差月内首末日，其余来源字段与真实记录逐项一致。
func checkCoveragePiece(t *testing.T, want, piece object) {
	t.Helper()
	if piece["monthFirst"] != want["monthFirst"] || piece["monthLast"] != want["monthLast"] {
		t.Fatal("月内片首末日错误", piece["monthFirst"], piece["monthLast"])
	}
	checkCoverageRow(t, want, piece)
}

// requireCoverageSnapshot 即使不可采用也必须签发非空快照，供后续翻页和权限复验。
func requireCoverageSnapshot(t *testing.T, reply object) {
	t.Helper()
	if snapshot, ok := reply["snapshot"].(string); !ok || snapshot == "" {
		t.Fatal("预览缺少非空快照")
	}
}

// requireCoverageControlled 问题清单可以省略，一旦出现只接受约定的大写下划线受控代码。
func requireCoverageControlled(t *testing.T, reply object) {
	t.Helper()
	if sizeOf(reply["issues"]) > 0 {
		payrollIssueCodes(t, reply)
	}
}

// requireCoverageSplit 换版后恰为两行：一日至十五日、十六日至月底，来源一致而行摘要不同，计数不变且仍可采用。
func requireCoverageSplit(t *testing.T, source, reply object) {
	t.Helper()
	rows, _ := reply["items"].([]any)
	if len(rows) != 2 || reply["eligible"] != true || sizeOf(reply["issues"]) != 0 {
		t.Fatal("职责换版应只拆为两行且仍可采用", len(rows), reply["eligible"], reply["issues"])
	}
	requireCoverageCounts(t, reply, 2)
	// 两行都来自同一实际段，只是月内片不同。
	last := source["monthLast"].(string)[8:]
	checkCoveragePiece(t, coveragePiece(source, "01", "15"), rows[0].(object))
	checkCoveragePiece(t, coveragePiece(source, "16", last), rows[1].(object))
	requireCoverageDistinct(t, rows)
	requireCoverageSnapshot(t, reply)
}

// requireCoverageDistinct 两个月内片的行摘要必须不同，合法换版也不产生任何不可计薪标记。
func requireCoverageDistinct(t *testing.T, rows []any) {
	t.Helper()
	first, second := rows[0].(object), rows[1].(object)
	if first["digest"] == second["digest"] {
		t.Fatal("两个月内片的行摘要相同，未覆盖各自的期间和依据")
	}
	// 行摘要覆盖期间和采用依据，计薪标记则始终为假。
	for _, row := range rows {
		if value := row.(object)["nonPayable"]; value != nil && value != false {
			t.Fatal("合法换版后的月内片被标记为不可计薪")
		}
	}
}

// splitCoverageDuty 把雇主职责的原依据截止到换版日，并以相同批准原单、来源、版本和事实另立续接行。
func splitCoverageDuty(t *testing.T, a *approvalEnv, day time.Time) *ent.HcmPerBasis {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	segment := db.HcmPerSegment.Query().OnlyX(ctx)
	row := db.HcmPerBasis.Query().Where(hcmperbasis.SegmentID(segment.ID), hcmperbasis.Kind("RESPONSIBILITY"), hcmperbasis.ObjectKey("EMPLOYER")).OnlyX(ctx)
	// 历史触发器只允许原行改截止日，换版事实另立新行，两行都不标记替代。
	db.HcmPerBasis.UpdateOne(row).SetValidUntil(day).ExecX(ctx)
	db.HcmPerBasis.Create().SetTenantID(row.TenantID).SetValidFrom(day).SetNillableValidUntil(row.ValidUntil).
		SetOriginBookID(row.OriginBookID).SetRevisionID(row.RevisionID).SetSegmentID(row.SegmentID).SetKind(row.Kind).
		SetSourceKey(row.SourceKey).SetObjectKey(row.ObjectKey).SetSourceVersion(row.SourceVersion).SetEvidence(row.Evidence).
		SetFacts(row.Facts).SetDigest(row.Digest).ExecX(ctx)
	return row
}

// coverageLinked 原行止于换版日，续接行自该日起接续原有效期，两行都不标记替代。
func coverageLinked(original *ent.HcmPerBasis, rows []*ent.HcmPerBasis, day time.Time) bool {
	if len(rows) != 2 || rows[0].ID != original.ID || !rows[1].ValidFrom.Equal(day) {
		return false
	}
	// 日期按纯业务日比较，空止日只与空止日相等。
	return coverageDayEqual(rows[0].ValidUntil, &day) && coverageDayEqual(rows[1].ValidUntil, original.ValidUntil) &&
		rows[0].ReplacedBy == nil && rows[1].ReplacedBy == nil
}

// coverageDayEqual 判断可空的数据库日期是否等于期望日期，任一为空时只有同为空才相等。
func coverageDayEqual(got, want *time.Time) bool {
	if got == nil || want == nil {
		return got == nil && want == nil
	}
	return got.Equal(*want)
}

// coverageSameDuty 续接行与原行保留相同的批准原单、来源、版本、凭据、摘要和事实正文。
func coverageSameDuty(original, row *ent.HcmPerBasis) bool {
	return row.RevisionID == original.RevisionID && row.SourceKey == original.SourceKey && row.SourceVersion == original.SourceVersion &&
		row.OriginBookID == original.OriginBookID && row.SegmentID == original.SegmentID && row.Kind == original.Kind &&
		row.ObjectKey == original.ObjectKey && row.Evidence == original.Evidence && row.Digest == original.Digest && string(row.Facts) == string(original.Facts)
}

// requireCoverageDuty 回读换版后的两条职责依据：期间在换版日首尾相接，引用、版本和内容与原批准一致且原单已获批准。
func requireCoverageDuty(t *testing.T, a *approvalEnv, original *ent.HcmPerBasis, day time.Time) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	rows := db.HcmPerBasis.Query().Where(hcmperbasis.SegmentID(original.SegmentID), hcmperbasis.Kind(original.Kind), hcmperbasis.ObjectKey(original.ObjectKey)).Order(ent.Asc(hcmperbasis.FieldValidFrom)).AllX(ctx)
	if !coverageLinked(original, rows, day) {
		t.Fatal("职责依据未在换版日首尾相接地换版", len(rows))
	}
	// 两行都保留原批准原单、来源、版本和事实。
	for _, row := range rows {
		if !coverageSameDuty(original, row) {
			t.Fatal("换版改变了批准原单、来源、版本或事实", row.ID)
		}
	}
	if db.HcmRevision.GetX(ctx, original.RevisionID).ApprovalState != "APPROVED" {
		t.Fatal("换版依据引用的原单未获批准")
	}
}

// cutCoverageMapping 把门店唯一的 HR 主核算映射截止到当地十六日零点，不设后继映射，其他来源保持不动。
func cutCoverageMapping(t *testing.T, a *approvalEnv, day time.Time) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	store := db.HcmPerSegment.Query().OnlyX(ctx).OrgID
	own := db.HcmBookOrg.Query().Where(hcmbookorg.BookID(a.book.ID), hcmbookorg.Business("HR"), hcmbookorg.Purpose("PRIMARY")).AllX(ctx)
	if len(own) != 1 || own[0].OrgID != store || own[0].ValidUntil != nil {
		t.Fatal("门店主核算映射不是本账套唯一且长期的一条", len(own))
	}
	// 截止时刻不含：十六日当日起该店没有任何主核算映射，也不设后继。
	db.HcmBookOrg.UpdateOne(own[0]).SetValidUntil(day).ExecX(ctx)
	after := db.HcmBookOrg.Query().Where(hcmbookorg.BookID(a.book.ID), hcmbookorg.Business("HR"), hcmbookorg.Purpose("PRIMARY")).AllX(ctx)
	if len(after) != 1 || after[0].ID != own[0].ID || after[0].ValidUntil == nil || !after[0].ValidUntil.Equal(day) {
		t.Fatal("主核算映射未按当地零点截止，或出现后继映射", len(after))
	}
}

// requireCoverageGap 映射中断缺后只露获权的前半月，整组不可采用，后半月不留下行、字段或计数。
func requireCoverageGap(t *testing.T, source, reply object) {
	t.Helper()
	rows, _ := reply["items"].([]any)
	if len(rows) != 1 {
		t.Fatal("映射中断缺时应只提供获权的前半月", len(rows))
	}
	piece := rows[0].(object)
	// 前半月止于十五日，没有账套映射的后半月不得露出。
	checkCoveragePiece(t, coveragePiece(source, "01", "15"), piece)
	requireCoverageCounts(t, reply, 1)
	requireCoverageBlocked(t, reply, piece)
	requireCoverageControlled(t, reply)
	requireCoverageSnapshot(t, reply)
}

// requireCoverageBlocked 整组不完整时结论不可采用，获权的前半月也不得标为可计薪。
func requireCoverageBlocked(t *testing.T, reply, piece object) {
	t.Helper()
	if reply["eligible"] != nil && reply["eligible"] != false {
		t.Fatal("主核算映射中断缺时仍给出可采用结论，把前半月当成了完整月")
	}
	if piece["nonPayable"] != true {
		t.Fatal("映射中断缺时前半月仍被标记为可计薪")
	}
}
