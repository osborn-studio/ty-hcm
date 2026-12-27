// 实际入职与月度预览共用原修订、主号和已执行凭证，测试不插入工作轴或工资。
package server_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmbookorg"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperbasis"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpereffect"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperpay"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffuse"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperterm"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/perroll"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// monthEntry65 除入职已经落地的原件外，只持有本次实际预览的授权与快照。
type monthEntry65 struct {
	*formal0037
	grant    *ent.HcmDirectGrant
	job      *ent.HcmPerEmployment
	seg      *ent.HcmPerSegment
	snapshot string
}

// checkMonth65 逐条从入职事务回读生效原件和当月唯一待遇。
func (x monthEntry65) checkMonth65(t *testing.T) {
	t.Helper()
	db, s := x.db.Client, x.seg
	pay := db.HcmPerPay.Query().Where(hcmperpay.EmploymentID(x.job.ID), hcmperpay.ReplacedByIsNil()).OnlyX(x.ctx)
	if pay.RevisionID != s.RevisionID || pay.OriginBookID != s.OriginBookID || !pay.ValidFrom.Equal(x.job.ValidFrom) || pay.AmountID <= 0 {
		t.Fatal("首笔待遇与入职原件不符")
	}
	// 只传任职段与已核准的各项责任，主号、状态、关系、待遇不能预置。
	p := directory.PayrollMonth{Tenant: x.job.TenantID, Job: x.job.ID, Employment: x.job.EmploymentNo, Book: x.book.ID, Month: x.day[:7], Zone: x.book.TimeZone, Posts: []directory.PayPost{x.post65(t, pay)}}
	got, err := p.StoredAxes(x.ctx, db)
	ensure(t, err)
	x.checkAxes65(t, got, pay)
}

// post65 用实际主岗、门店主核算范围和首笔政策核对期间。
func (x monthEntry65) post65(t *testing.T, pay *ent.HcmPerPay) directory.PayPost {
	t.Helper()
	db, s := x.db.Client, x.seg
	book := db.HcmBookOrg.Query().Where(hcmbookorg.BookID(x.book.ID), hcmbookorg.OrgID(s.OrgID), hcmbookorg.Purpose("PRIMARY"), hcmbookorg.Business("HR")).OnlyX(x.ctx)
	span := perroll.Window{From: s.ValidFrom.Format(time.DateOnly)}
	q := perstore.Lookup{Tenant: s.TenantID, Book: s.OriginBookID, Store: fmt.Sprint(s.OrgID), Day: s.ValidFrom}
	source, err := q.Duty(x.ctx, db, perstore.DutyRequest{Company: x.job.EmployerKey, Group: s.PayGroup})
	ensure(t, err)
	if source.Payroll.ID != pay.PolicyID || book.ValidFrom.After(s.ValidFrom) || book.ValidUntil != nil {
		t.Fatal("入职核算账套或工资政策不符")
	}
	// 工资组和支付责任独立取自双人核准的政策。
	post := directory.PayPost{Job: s.EmploymentID, ID: s.ID, Number: s.SegmentNo, Kind: s.Kind, Share: s.ShareKey, FTE: s.Fte, Period: span}
	post.Terms = directory.PayTerms{Group: source.PayGroup, Payor: source.Payor, Currency: source.Currency, Unit: source.Unit}
	post.Books = []perroll.Book{{ID: book.BookID, Period: perroll.Window{From: book.ValidFrom.Format(time.DateOnly)}}}
	post.Sources = x.sources65(t, source.EntryProof)
	return post
}

// sources65 按原任职的每份依据行回查职责，授权范围使用本次成功核验的快照。
func (x monthEntry65) sources65(t *testing.T, p perstore.EntryProof) []directory.PayAxis {
	t.Helper()
	rows := x.db.Client.HcmPerBasis.Query().Where(hcmperbasis.SegmentID(x.seg.ID), hcmperbasis.ReplacedByIsNil()).AllX(x.ctx)
	ensure(t, perstore.CheckPayrollBasis(x.job, x.seg, rows))
	duties := map[string]string{"PAYOR": p.Payor, "EMPLOYER": p.Company, "WORKSITE": p.Worksite, "OPERATOR": p.Operator, "DECLARANT": p.Declarant, "LEGAL": p.Legal}
	var out []directory.PayAxis
	for _, r := range rows {
		v := directory.PayAxis{ID: r.ID, Revision: r.RevisionID, Version: r.SourceVersion, Name: r.Kind, Value: r.ObjectKey, Digest: r.Digest, Period: perroll.Window{From: r.ValidFrom.Format(time.DateOnly)}}
		if r.Kind == "RESPONSIBILITY" {
			v.Name, v.Value = r.ObjectKey, duties[r.ObjectKey]
		}
		out = append(out, v)
	}
	// 当前营业范围来自预览人真实直授，覆盖当月末。
	g := x.grant
	span := perroll.Window{From: g.DateFrom.Format(time.DateOnly), Until: g.DateTo.AddDate(0, 0, 1).Format(time.DateOnly)}
	return append(out, directory.PayAxis{Name: "SCOPE", ID: g.ID, Value: g.ItemID, Version: g.Version, Revision: x.seg.RevisionID, Digest: x.snapshot, Period: span})
}

// checkAxes65 逐一比对实际行号、期间起点、工作号、待遇号和原件修订。
func (x monthEntry65) checkAxes65(t *testing.T, p directory.PayrollMonth, pay *ent.HcmPerPay) {
	t.Helper()
	db := x.db.Client
	use := db.HcmPerStaffUse.Query().Where(hcmperstaffuse.EmploymentID(x.job.ID), hcmperstaffuse.Role("WORK"), hcmperstaffuse.ReplacedByIsNil()).OnlyX(x.ctx)
	staff := db.HcmPerStaffOwner.GetX(x.ctx, use.OwnerID).StaffNo
	term := db.HcmPerTerm.Query().Where(hcmperterm.EmploymentID(x.job.ID), hcmperterm.ReplacedByIsNil()).AllX(x.ctx)
	ids := map[string]int64{"STAFF": use.ID}
	values := map[string]string{"STAFF": staff, "PAY_BASIS": fmt.Sprint(pay.ID), "RELATION": x.job.RelationKind}
	for _, r := range term {
		ids[r.Axis] = r.ID
		if r.Axis == "STATUS" {
			values[r.Axis] = r.ValueKey
		}
	}
	// 前三个工作轴不能从段字段或单一待遇轴推算。
	verifyAxes65(t, p, ids, values)
	x.checkPiece65(t, p, pay, staff)
}

// verifyAxes65 缺轴、重轴或发单原件与实际期间不符时不得通过。
func verifyAxes65(t *testing.T, p directory.PayrollMonth, ids map[string]int64, values map[string]string) {
	t.Helper()
	if len(p.Axes) != 4 || len(ids) != 4 || len(values) != 4 || len(p.Rates) != 1 {
		t.Fatal("未按入职实写读取四条期间轴")
	}
	for _, v := range p.Axes {
		if v.ID != ids[v.Name] || v.Value != values[v.Name] || v.Revision != p.Rates[0].Revision || v.Period.From != p.Period.From || v.Period.Until != "" {
			t.Fatal("轴与实际原件不符", v.Name)
		}
		delete(ids, v.Name)
	}
	if len(ids) != 0 {
		t.Fatal("遗漏工作轴")
	}
}

// checkPiece65 来源只包含密文引用，预览须恰好计薪一次。
func (x monthEntry65) checkPiece65(t *testing.T, p directory.PayrollMonth, pay *ent.HcmPerPay, staff string) {
	t.Helper()
	if p.Rates[0].AmountID != pay.AmountID || p.Rates[0].Revision != pay.RevisionID {
		t.Fatal("未绑定实际工资密文或原修订")
	}
	rows, err := p.Preview()
	ensure(t, err)
	if len(rows) != 1 || !rows[0].CountPay || rows[0].PayID != pay.ID || rows[0].Staff != staff || rows[0].Period.From != x.day || rows[0].Segment != x.seg.SegmentNo {
		t.Fatal("实际工作未形成唯一首片")
	}
}

// TestPER0065OnboardAxes 正式发单、本人填写、核准和到岗后，从原账重取核算月。
func TestPER0065OnboardAxes(t *testing.T) {
	m := startPayroll65(t)
	x := m.formal0037
	// 只有执行真正落地以后才能查到这次的雇佣、主职和工资。
	d := x.register0037(t)
	v, ap := x.approve0037(t, d)
	x.arrive0037(t, v, ap)
	m.seg = x.db.Client.HcmPerSegment.Query().Where(hcmpersegment.RevisionID(d.RevisionID), hcmpersegment.Kind("PRIMARY")).OnlyX(x.ctx)
	m.job = x.db.Client.HcmPerEmployment.GetX(x.ctx, m.seg.EmploymentID)
	m.preview65(t)
	m.checkMonth65(t)
	// 首位员工由双人启用，不得要求补打卡，也不能跳过其原号和工资。
	m.seg = x.db.Client.HcmPerSegment.GetX(x.ctx, x.primary)
	m.job = x.db.Client.HcmPerEmployment.GetX(x.ctx, m.seg.EmploymentID)
	m.checkMonth65(t)
	m.checkOpening65(t)
}

// preview65 预览必须可采用且只覆盖本次实际入职工资组，不能只验 HTTP 成功。
func (x *monthEntry65) preview65(t *testing.T) {
	t.Helper()
	q := object{"bookId": fmt.Sprint(x.book.ID), "company": x.job.EmployerKey, "payGroup": x.seg.PayGroup, "month": x.day[:7]}
	before := payrollWriteCounts(t, x.approvalEnv)
	reply := payrollPreview(t, x.reader, q, 200)
	if reply["eligible"] != true || sizeOf(reply["issues"]) != 0 || reply["payable"] != float64(2) {
		t.Error("真实入职预览不可采用", reply["issues"], reply["rows"])
	}
	x.snapshot, _ = reply["snapshot"].(string)
	if x.snapshot == "" || before != payrollWriteCounts(t, x.approvalEnv) {
		t.Fatal("预览缺少快照或产生写入")
	}
	x.checkPeople65(t, reply)
}

// checkPeople65 同组应当同时显示启用员工和首位新办员工，以工作和工号分别定位。
func (x *monthEntry65) checkPeople65(t *testing.T, reply object) {
	t.Helper()
	rows, _ := reply["items"].([]any)
	if len(rows) != 2 {
		t.Fatal("首位员工或新员工预览缺失", len(rows))
	}
	want := map[string]bool{"0008": true, "ST00001": true}
	for _, v := range rows {
		row := v.(object)
		staff, _ := row["staffNo"].(string)
		if !want[staff] || row["monthFirst"] != x.day || row["nonPayable"] == true {
			t.Error("当日原号或可计薪状态不符", staff, row["nonPayable"])
		}
		// 新员工必须带出发单产生的工作号和段号。
		if staff == "ST00001" && (row["employmentNo"] != x.job.EmploymentNo || row["segmentNo"] != x.seg.SegmentNo) {
			t.Error("新员工预览串到其他工作")
		}
		delete(want, staff)
	}
	if len(want) != 0 {
		t.Error("漏人")
	}
}

// checkOpening65 只在内存副本上试换标识和来源，启用依据不可当作旧入职，也不接受补造亲验。
func (x monthEntry65) checkOpening65(t *testing.T) {
	t.Helper()
	rows := x.db.Client.HcmPerBasis.Query().Where(hcmperbasis.SegmentID(x.seg.ID), hcmperbasis.ReplacedByIsNil()).AllX(x.ctx)
	var versions []perstore.PayrollBasisVersion
	for _, r := range rows {
		if r.ProofSchema != "OPENING" {
			t.Fatal("启用依据没有独立标识")
		}
		versions = append(versions, perstore.PayrollBasisVersion{Schema: "LEGACY", Row: r})
	}
	if perstore.CheckLegacyPayrollBasis(x.job, x.seg, versions) == nil {
		t.Fatal("伪装旧凭证")
	}
	// 身份、原单、组和核准命令都受独立约束，即使重算摘要也不能借用。
	for k, v := range map[string]any{"arrivalDate": x.day, "bookId": x.book.ID + 1, "revisionId": x.seg.RevisionID + 1, "groupId": 0, "checkCommandId": 0, "schema": "DIRECT", "lineId": 0, "version": 2} {
		if perstore.CheckPayrollBasis(x.job, x.seg, changeBasis65(t, rows, k, v)) == nil {
			t.Error("接受错误启用来源", k)
		}
	}
	x.checkSources65(t, rows)
	rejectUnknown65(t, x.job, x.seg, rows)
}

// changeBasis65 在重算过摘要的正文上单独检验每个来源字段。
func changeBasis65(t *testing.T, rows []*ent.HcmPerBasis, k string, v any) []*ent.HcmPerBasis {
	t.Helper()
	next := make([]*ent.HcmPerBasis, len(rows))
	for i, r := range rows {
		var body object
		ensure(t, json.Unmarshal(r.Facts, &body))
		if _, ok := body["attendance"]; ok {
			t.Fatal("启用伪造报到")
		}
		// 仅复制本行，原始依据还用于核对下一个错误字段。
		clone := *r
		body[k] = v
		clone.Facts, clone.Digest = digestSpec(t, body)
		next[i] = &clone
	}
	return next
}

// checkSources65 正文结构无误也不能替代核准原件，回执只对本组生效。
func (x monthEntry65) checkSources65(t *testing.T, rows []*ent.HcmPerBasis) {
	t.Helper()
	db := x.db.Client
	effects := db.HcmPerEffect.Query().Where(hcmpereffect.RevisionID(x.seg.RevisionID)).AllX(x.ctx)
	src, err := perstore.LoadOpeningPayroll(x.ctx, db, x.job.TenantID, rows)
	ensure(t, err)
	if !src.Matches(rows, effects) {
		t.Fatal("独立核准来源缺失")
	}
	// 正整数外键、完整字段和正确摘要仍须与本企业核准原件逐项相符。
	for key, value := range map[string]any{"operator": "other", "lineId": 999999, "postId": 999999, "reviewId": 999999, "checkCommandId": 999999, "policyId": 999999, "enableId": 999999} {
		if src.Matches(changeBasis65(t, rows, key, value), effects) {
			t.Error("错用正式原件", key)
		}
	}
	other := *effects[0]
	other.ResultRef = "group:999999"
	if src.Matches(rows, []*ent.HcmPerEffect{&other}) {
		t.Fatal("接受其他启用组回执")
	}
}

// startPayroll65 发单前扩展实际工资查看权和业务期限，不修改入职用工、工号或审批结论。
func startPayroll65(t *testing.T) monthEntry65 {
	t.Helper()
	x := startFormalWith0037(t, formalOptions0037{Extend: func(items []object) []object {
		payrollRosterItems(slices.Clone(items))
		return items
	}})
	grant := payrollRosterGrant(t, x.fixture, payrollReaderID(t, x.approvalEnv), x.book.TimeZone)
	id, err := strconv.ParseInt(fmt.Sprint(grant["id"]), 10, 64)
	ensure(t, err)
	return monthEntry65{formal0037: x, grant: x.db.Client.HcmDirectGrant.GetX(x.ctx, id)}
}

// TestPER0065FormalLabor 正式劳务免占另核已密封原因，不能用空引用、普通全职或另一条凭据代替。
func TestPER0065FormalLabor(t *testing.T) {
	m := startPayroll65(t)
	m.job = m.employ0037(t, formalApplicant0037{Relation: "LABOR", Exempt: true, Reason: "合成劳务免占已核准"})
	db, ctx := m.db.Client, m.ctx
	m.seg = db.HcmPerSegment.Query().Where(hcmpersegment.EmploymentID(m.job.ID), hcmpersegment.Kind("PRIMARY")).OnlyX(ctx)
	if m.job.RelationKind != "LABOR" || !m.seg.SeatExempt || m.seg.ExemptRef == nil || *m.seg.ExemptRef <= 0 {
		t.Fatal("缺实际劳务免占依据")
	}
	m.preview65(t)
	m.checkMonth65(t)
	// 不写回实际任职，仅将内存副本换成错误的免占引用。
	rows := db.HcmPerBasis.Query().Where(hcmperbasis.SegmentID(m.seg.ID), hcmperbasis.ReplacedByIsNil()).AllX(ctx)
	seg := *m.seg
	other := *seg.ExemptRef + 1
	seg.ExemptRef = &other
	if perstore.CheckPayrollBasis(m.job, &seg, rows) == nil {
		t.Error("劳务免占引用被替换")
	}
}
