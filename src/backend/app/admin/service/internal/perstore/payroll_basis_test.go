// 工资核算依据测试仅使用合成的入职、调动及借调批准件，不访问数据库。
package perstore

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// payrollBasisOrigin 描述实际落库时使用的原单及批准版本。
type payrollBasisOrigin struct {
	Tenant   int64  // 企业标识
	Book     int64  // 原办理账套
	Revision int64  // 原单修订
	Version  int64  // 批准来源版本
	Segment  int64  // 任职段标识
	Source   string // 批准来源键
	Evidence string // 批准凭据
}

// payrollBasisItem 描述一条依据的类型和受控对象。
type payrollBasisItem struct {
	kind   string // 依据类型
	object string // 受控对象
}

// payrollBasisFixture 汇集一次核对所需的合成实体。
type payrollBasisFixture struct {
	job  *ent.HcmPerEmployment // 实际雇佣
	seg  *ent.HcmPerSegment    // 当前任职段
	rows []*ent.HcmPerBasis    // 当前输出片完整依据
}

// payrollBasisChange 描述对合法夹具的一项破坏。
type payrollBasisChange struct {
	name   string                     // 场景名称
	change func(*payrollBasisFixture) // 单项改动
}

// payrollBasisDay 返回与批准件一致的到岗业务日。
func payrollBasisDay() time.Time {
	return time.Date(2028, 2, 1, 0, 0, 0, 0, time.UTC)
}

// payrollBasisEntryOrigin 返回入职真实落库使用的原单版本。
func payrollBasisEntryOrigin() payrollBasisOrigin {
	return payrollBasisOrigin{
		Tenant: 1, Book: 2, Revision: 31, Version: 7, Segment: 4,
		Source: "entry-source", Evidence: "approval-entry",
	}
}

// payrollBasisEntryProof 返回字段完整的真实 EntryProof 合成值。
func payrollBasisEntryProof() EntryProof {
	p := EntryProof{
		Book: "2", Company: "company-a", Store: "11", Source: "entry-source",
		Version: "7", Segment: "segment-a", Revision: "31", Arrival: "2028-02-01",
	}
	p.Service, p.Authority, p.Attendance, p.State = "PER_ENTRY", "LOCAL", "attendance-a", "ARRIVED"
	p.Org, p.Position, p.Quota, p.Worksite = "11", "position-a", "quota-a", "worksite-a"
	p.Relation, p.Status, p.Zone = "EMPLOYEE", "REGULAR", "Asia/Shanghai"
	p.PayGroup, p.Payor, p.Currency = "monthly-a", "payor-a", "CNY"
	p.Operator, p.Legal, p.Declarant = "operator-a", "legal-a", "declarant-a"
	p.Calendar, p.Center, p.Ratio = "calendar-a", "center-a", "1"
	return p
}

// payrollBasisJob 按入职持久化字段构造实际雇佣。
func payrollBasisJob(p EntryProof, o payrollBasisOrigin) *ent.HcmPerEmployment {
	return &ent.HcmPerEmployment{
		ID: 3, TenantID: o.Tenant, OriginBookID: o.Book, RevisionID: o.Revision,
		EmploymentNo: "E31", PersonID: 8, EmployerKey: p.Company,
		RelationKind: p.Relation, RelationProof: o.Evidence, ValidFrom: payrollBasisDay(),
	}
}

// payrollBasisSegment 按任职持久化字段构造当前段。
func payrollBasisSegment(p EntryProof, o payrollBasisOrigin) *ent.HcmPerSegment {
	s := &ent.HcmPerSegment{
		ID: o.Segment, TenantID: o.Tenant, OriginBookID: o.Book, RevisionID: o.Revision,
		SegmentNo: p.Segment, EmploymentID: 3, Kind: "PRIMARY", OrgID: 11,
		ValidFrom: payrollBasisDay(), PositionKey: p.Position, QuotaKey: p.Quota,
	}
	s.WorksiteKey, s.SiteZone = p.Worksite, p.Zone
	s.PayGroup, s.PayorKey, s.Currency = p.PayGroup, p.Payor, p.Currency
	s.ProofRef = o.Evidence
	return s
}

// payrollBasisNewFixture 以同一批准件建立互相关联的完整夹具。
func payrollBasisNewFixture(t *testing.T, p EntryProof, raw []byte, o payrollBasisOrigin) *payrollBasisFixture {
	t.Helper()
	f := &payrollBasisFixture{job: payrollBasisJob(p, o), seg: payrollBasisSegment(p, o)}
	f.rows = payrollBasisRows(t, p, raw, o)
	return f
}

// payrollBasisNewEntry 返回采用真实 EntryProof 格式的合法夹具。
func payrollBasisNewEntry(t *testing.T) *payrollBasisFixture {
	t.Helper()
	p := payrollBasisEntryProof()
	return payrollBasisNewFixture(t, p, payrollBasisJSON(t, p), payrollBasisEntryOrigin())
}

// payrollBasisRows 按 writeBasis 的五种单项及六类职责构造依据。
func payrollBasisRows(t *testing.T, p EntryProof, raw []byte, o payrollBasisOrigin) []*ent.HcmPerBasis {
	t.Helper()
	sum := payrollBasisDigest(t, raw)
	org := p.Org
	// 调动和借调批准件的接收门店就是实际组织。
	if org == "" {
		org = p.Store
	}
	items := []payrollBasisItem{{"ORG", org}, {"POSITION", p.Position}, {"QUOTA", p.Quota}, {"PAY_GROUP", p.PayGroup}, {"COST", p.Center}}
	items = append(items, payrollBasisDuties()...)
	rows := make([]*ent.HcmPerBasis, 0, len(items))
	// 按真实落库顺序生成全部单项和职责。
	for _, item := range items {
		rows = append(rows, payrollBasisRow(raw, sum, o, item))
	}
	return rows
}

// payrollBasisDuties 返回真实落库的六类职责代码，主体值留在批准件中。
func payrollBasisDuties() []payrollBasisItem {
	return []payrollBasisItem{
		{"RESPONSIBILITY", "EMPLOYER"}, {"RESPONSIBILITY", "PAYOR"},
		{"RESPONSIBILITY", "WORKSITE"}, {"RESPONSIBILITY", "OPERATOR"},
		{"RESPONSIBILITY", "DECLARANT"}, {"RESPONSIBILITY", "LEGAL"},
	}
}

// payrollBasisRow 按 HcmPerBasis 实际字段构造一条批准依据。
func payrollBasisRow(raw []byte, sum string, o payrollBasisOrigin, item payrollBasisItem) *ent.HcmPerBasis {
	return &ent.HcmPerBasis{
		TenantID: o.Tenant, OriginBookID: o.Book, RevisionID: o.Revision, SegmentID: o.Segment,
		ValidFrom: payrollBasisDay(), Kind: item.kind, SourceKey: o.Source, ObjectKey: item.object,
		SourceVersion: o.Version, Evidence: o.Evidence, Facts: raw, Digest: sum,
	}
}

// payrollBasisJSON 使用带空白 JSON 验证规范化摘要而非原始字节摘要。
func payrollBasisJSON(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.MarshalIndent(value, "", "  ")
	// 序列化失败时不能继续构造批准件。
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// payrollBasisDigest 使用生产规范化函数计算批准件摘要。
func payrollBasisDigest(t *testing.T, raw []byte) string {
	t.Helper()
	normalized, err := normalizedSpec(raw)
	// 非规范 JSON 不能形成有效测试摘要。
	if err != nil {
		t.Fatal(err)
	}
	return digest(normalized)
}

// payrollBasisReplaceFacts 重签全部行，隔离内容关联错误与摘要错误。
func (f *payrollBasisFixture) payrollBasisReplaceFacts(t *testing.T, value any) {
	t.Helper()
	raw := payrollBasisJSON(t, value)
	sum := payrollBasisDigest(t, raw)
	// 所有行必须重签为同一份新批准件。
	for _, row := range f.rows {
		row.Facts, row.Digest = raw, sum
	}
}

// payrollBasisFind 返回指定类型和对象的测试行。
func payrollBasisFind(t *testing.T, rows []*ent.HcmPerBasis, kind, object string) *ent.HcmPerBasis {
	t.Helper()
	// 逐行定位指定职责或受控对象。
	for _, row := range rows {
		// 类型和对象必须同时匹配。
		if row.Kind == kind && row.ObjectKey == object {
			return row
		}
	}
	t.Fatalf("缺少测试依据 %s/%s", kind, object)
	return nil
}

// payrollBasisWithout 删除指定依据，模拟当前输出片缺版。
func payrollBasisWithout(rows []*ent.HcmPerBasis, kind, object string) []*ent.HcmPerBasis {
	out := make([]*ent.HcmPerBasis, 0, len(rows))
	// 保留当前输出片的其他必需依据。
	for _, row := range rows {
		// 指定对象缺版时只移除目标行。
		if row.Kind == kind && (object == "" || row.ObjectKey == object) {
			continue
		}
		out = append(out, row)
	}
	return out
}

// payrollBasisCostRow 构造一个中心独立的精确比例批准版本。
func payrollBasisCostRow(t *testing.T, p EntryProof, o payrollBasisOrigin, cost [2]string) *ent.HcmPerBasis {
	t.Helper()
	p.Center, p.Ratio = cost[0], cost[1]
	raw := payrollBasisJSON(t, p)
	return payrollBasisRow(raw, payrollBasisDigest(t, raw), o, payrollBasisItem{"COST", p.Center})
}

// payrollBasisWithCosts 返回只含两个指定成本中心的合法基础夹具。
func payrollBasisWithCosts(t *testing.T, left, right [2]string) *payrollBasisFixture {
	t.Helper()
	f := payrollBasisNewEntry(t)
	p, o := payrollBasisEntryProof(), payrollBasisEntryOrigin()
	f.rows = payrollBasisWithout(f.rows, "COST", "")
	f.rows = append(f.rows, payrollBasisCostRow(t, p, o, left), payrollBasisCostRow(t, p, o, right))
	return f
}

// payrollBasisExpectValid 要求完整且一致的依据通过核对。
func payrollBasisExpectValid(t *testing.T, f *payrollBasisFixture) {
	t.Helper()
	// 任何真实校验错误都说明合法夹具被破坏。
	if err := CheckPayrollBasis(f.job, f.seg, f.rows); err != nil {
		t.Fatalf("合法工资依据应通过，实际 %v", err)
	}
}

// payrollBasisExpectError 要求缺失、重叠或被破坏的依据阻止签发。
func payrollBasisExpectError(t *testing.T, f *payrollBasisFixture) {
	t.Helper()
	// 空错误表示非法依据被错误放行。
	if err := CheckPayrollBasis(f.job, f.seg, f.rows); err == nil {
		t.Fatal("非法工资依据应返回错误")
	}
}

// TestPERSlicesPayrollBasisEntryValid 验证规范摘要及责任独立换版。
func TestPERSlicesPayrollBasisEntryValid(t *testing.T) {
	f := payrollBasisNewEntry(t)
	p, o := payrollBasisEntryProof(), payrollBasisEntryOrigin()
	p.Source, p.Version, p.Revision = "duty-source-v2", "8", "32"
	o.Source, o.Version, o.Revision, o.Evidence = p.Source, 8, 32, "approval-duty-v2"
	raw := payrollBasisJSON(t, p)
	row := payrollBasisFind(t, f.rows, "RESPONSIBILITY", "OPERATOR")
	*row = *payrollBasisRow(raw, payrollBasisDigest(t, raw), o, payrollBasisItem{"RESPONSIBILITY", "OPERATOR"})
	payrollBasisExpectValid(t, f)
}

// TestPERSlicesPayrollBasisResponsibilityValue 验证六类职责均有明确主体值。
func TestPERSlicesPayrollBasisResponsibilityValue(t *testing.T) {
	f := payrollBasisNewEntry(t)
	p := payrollBasisEntryProof()
	p.Operator = ""
	f.payrollBasisReplaceFacts(t, p)
	payrollBasisExpectError(t, f)
}

// TestPERSlicesPayrollBasisMissingVersion 验证任一必需依据缺版均阻断。
func TestPERSlicesPayrollBasisMissingVersion(t *testing.T) {
	cases := []payrollBasisItem{{"ORG", ""}, {"POSITION", ""}, {"QUOTA", ""}, {"PAY_GROUP", ""}, {"COST", ""}, {"RESPONSIBILITY", "OPERATOR"}}
	// 逐项验证同一非法口径。
	for _, tc := range cases {
		t.Run(tc.kind+tc.object, func(t *testing.T) {
			f := payrollBasisNewEntry(t)
			f.rows = payrollBasisWithout(f.rows, tc.kind, tc.object)
			payrollBasisExpectError(t, f)
		})
	}
}

// TestPERSlicesPayrollBasisOverlap 验证单版、职责及成本中心不得重叠。
func TestPERSlicesPayrollBasisOverlap(t *testing.T) {
	t.Run("单版重叠", func(t *testing.T) {
		f := payrollBasisNewEntry(t)
		duplicate := *f.rows[0]
		f.rows = append(f.rows, &duplicate)
		payrollBasisExpectError(t, f)
	})
	t.Run("职责重叠", func(t *testing.T) {
		f := payrollBasisNewEntry(t)
		duplicate := *f.rows[5]
		f.rows = append(f.rows, &duplicate)
		payrollBasisExpectError(t, f)
	})
	// 成本相同中心即使比例合计为一也属于重叠。
	t.Run("成本中心重复", func(t *testing.T) {
		f := payrollBasisWithCosts(t, [2]string{"center-a", "0.5"}, [2]string{"center-a", "0.5"})
		payrollBasisExpectError(t, f)
	})
}

// TestPERSlicesPayrollBasisCostTotal 验证固定精度比例必须恰好等于一。
func TestPERSlicesPayrollBasisCostTotal(t *testing.T) {
	unbalanced := payrollBasisWithCosts(t, [2]string{"center-a", "0.33333333"}, [2]string{"center-b", "0.66666666"})
	payrollBasisExpectError(t, unbalanced)
	balanced := payrollBasisWithCosts(t, [2]string{"center-a", "0.12345678"}, [2]string{"center-b", "0.87654322"})
	payrollBasisExpectValid(t, balanced)
}

// TestPERSlicesPayrollBasisDigestTampered 验证明文改动不能沿用原摘要。
func TestPERSlicesPayrollBasisDigestTampered(t *testing.T) {
	f := payrollBasisNewEntry(t)
	// 只篡改批准件正文，保留原摘要。
	for _, row := range f.rows {
		row.Facts = bytes.ReplaceAll(row.Facts, []byte("position-a"), []byte("position-x"))
	}
	payrollBasisExpectError(t, f)
}

// payrollBasisTerm 返回真实调动或借调使用的嵌套 Target 批准件。
func payrollBasisTerm(axis string) (EntryProof, TermProof) {
	p := payrollBasisEntryProof()
	p.Book, p.Source, p.Version, p.Revision = "", "", "", ""
	p.Arrival, p.Service, p.Authority, p.Attendance, p.State, p.Org = "", "", "", "", "", ""
	target := &TransferTarget{EntryProof: p, Object: "store-11", Occupancy: "occupancy-b"}
	term := TermProof{Target: target, Book: "2", Company: "company-old", Job: "E31", Store: "10", Axis: axis, Day: "2028-02-01"}
	term.Service, term.Authority, term.Owner = payrollBasisTermService(axis), "LOCAL", "owner-a"
	return p, term
}

// payrollBasisTermService 返回异动对应的真实处理服务。
func payrollBasisTermService(axis string) string {
	// 借调与兼职共用额外任职处理服务。
	if axis == "SECONDMENT" {
		return "PER_ADDITIONAL"
	}
	return "PER_TRANSFER"
}

// payrollBasisNewTerm 返回采用 TermProof.Target 的合法接收段夹具。
func payrollBasisNewTerm(t *testing.T, axis string) *payrollBasisFixture {
	t.Helper()
	p, term := payrollBasisTerm(axis)
	o := payrollBasisEntryOrigin()
	o.Revision, o.Version, o.Source, o.Evidence = 32, 9, "transfer-source", "approval-transfer"
	f := payrollBasisNewFixture(t, p, payrollBasisJSON(t, term), o)
	// 借调接收段必须保留核准派出段。
	if axis == "SECONDMENT" {
		parent := int64(44)
		f.seg.Kind, f.seg.ParentID = "SECONDMENT", &parent
	}
	return f
}

// TestPERSlicesPayrollBasisTermNested 验证调动及借调均解析嵌套接收信息。
func TestPERSlicesPayrollBasisTermNested(t *testing.T) {
	// 分别验证调动和借调的真实嵌套批准件。
	for _, axis := range []string{"TRANSFER", "SECONDMENT"} {
		t.Run(axis, func(t *testing.T) {
			payrollBasisExpectValid(t, payrollBasisNewTerm(t, axis))
		})
	}
}

// TestPERSlicesPayrollBasisTermNestedMismatch 验证重签后的嵌套内容仍须对应当前段。
func TestPERSlicesPayrollBasisTermNestedMismatch(t *testing.T) {
	f := payrollBasisNewTerm(t, "TRANSFER")
	_, term := payrollBasisTerm("TRANSFER")
	term.Target.Position = "position-x"
	f.payrollBasisReplaceFacts(t, term)
	payrollBasisExpectError(t, f)
	f = payrollBasisNewTerm(t, "TRANSFER")
	_, term = payrollBasisTerm("TRANSFER")
	term.Target = nil
	f.payrollBasisReplaceFacts(t, term)
	payrollBasisExpectError(t, f)
}

// payrollBasisAssociationCases 提供企业、原单及任职段关联的单项破坏。
func payrollBasisAssociationCases() []payrollBasisChange {
	cases := []payrollBasisChange{
		{"依据企业", func(f *payrollBasisFixture) { f.rows[0].TenantID = 2 }},
		{"原办理账套", func(f *payrollBasisFixture) { f.rows[0].OriginBookID = 9 }},
		{"原单修订", func(f *payrollBasisFixture) { f.rows[0].RevisionID = 32 }},
		{"批准来源", func(f *payrollBasisFixture) { f.rows[0].SourceKey = "other" }},
		{"批准版本缺失", func(f *payrollBasisFixture) { f.rows[0].SourceVersion = 0 }},
		{"任职段标识", func(f *payrollBasisFixture) { f.rows[0].SegmentID = 5 }},
		{"任职段号", func(f *payrollBasisFixture) { f.seg.SegmentNo = "segment-x" }},
		{"雇佣关联", func(f *payrollBasisFixture) { f.seg.EmploymentID = 9 }},
	}
	// 支付与目录关联另行分组，保持夹具表清晰。
	return append(cases, payrollBasisPaymentAssociationCases()...)
}

// payrollBasisPaymentAssociationCases 提供支付、岗位及工作地关联的单项破坏。
func payrollBasisPaymentAssociationCases() []payrollBasisChange {
	return []payrollBasisChange{
		{"实际雇主", func(f *payrollBasisFixture) { f.job.EmployerKey = "company-x" }},
		{"工资组", func(f *payrollBasisFixture) { f.seg.PayGroup = "monthly-x" }},
		{"发薪方", func(f *payrollBasisFixture) { f.seg.PayorKey = "payor-x" }},
		{"岗位", func(f *payrollBasisFixture) { f.seg.PositionKey = "position-x" }},
		{"工作地", func(f *payrollBasisFixture) { f.seg.WorksiteKey = "worksite-x" }},
		{"币种", func(f *payrollBasisFixture) { f.seg.Currency = "USD" }},
		{"组织", func(f *payrollBasisFixture) { f.seg.OrgID = 12 }},
		{"批准凭据", func(f *payrollBasisFixture) { f.rows[0].Evidence = "approval-x" }},
	}
}

// TestPERSlicesPayrollBasisAssociations 验证全部关键关联不得借版或跨段。
func TestPERSlicesPayrollBasisAssociations(t *testing.T) {
	// 逐项验证同一非法口径。
	for _, tc := range payrollBasisAssociationCases() {
		t.Run(tc.name, func(t *testing.T) {
			f := payrollBasisNewEntry(t)
			tc.change(f)
			payrollBasisExpectError(t, f)
		})
	}
}

// payrollBasisIndependentVersion 按真实落库口径构造夹具，批准件记录原始来源版本，依据行记录批准政策修订号。
func payrollBasisIndependentVersion(t *testing.T) *payrollBasisFixture {
	t.Helper()
	o := payrollBasisEntryOrigin()
	// writeBasis 取批准政策行的 RevisionNo，EntryApproval 另把被审批的原始来源版本写入批准件。
	o.Version = 12
	p := payrollBasisEntryProof()
	return payrollBasisNewFixture(t, p, payrollBasisJSON(t, p), o)
}

// TestPERSlicesPayrollIndependentVersions 验证原始来源版本与批准政策修订可以不等，缺批准版本仍拒绝。
func TestPERSlicesPayrollIndependentVersions(t *testing.T) {
	t.Run("版本独立应通过", func(t *testing.T) {
		payrollBasisExpectValid(t, payrollBasisIndependentVersion(t))
	})
	t.Run("批准版本缺失拒绝", func(t *testing.T) {
		f := payrollBasisIndependentVersion(t)
		// 全部依据行均未记录批准政策修订号。
		for _, row := range f.rows {
			row.SourceVersion = 0
		}
		payrollBasisExpectError(t, f)
	})
}
