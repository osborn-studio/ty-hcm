// 工资预览可见片的份额数量核对：缺值与非法值以受控缺版阻止整组采用，明示零原样保留并计人。
// 样本全部为合成数据，只在内存中构造已获权的片，不访问数据库。
package directory

import (
	"slices"
	"testing"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perroll"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// payrollQuantityMonth 合成样本的工资月：上海 2028 年 2 月，含闰日。
var payrollQuantityMonth = orgfacts.Period{From: "2028-02-01", Until: "2028-03-01"}

// payrollQuantityBook 合成样本的唯一主核算账套，同时是当前登录账套。
const payrollQuantityBook int64 = 17

// payrollQuantityPrimary 构造乙店主职片 S2：16 日起长期有效，工资组 X、份额 A，数量取参数。
func payrollQuantityPrimary(fte string) *payrollSubject {
	person := &ent.HcmPerPerson{ID: 3, PersonNo: "P-0007", State: "ACTIVE"}
	job := &ent.HcmPerEmployment{ID: 5, EmploymentNo: "E-0007", PersonID: 3, EmployerKey: "company", RelationKind: "FULL_TIME"}
	segment := &ent.HcmPerSegment{ID: 9, SegmentNo: "S2", EmploymentID: 5, Kind: "PRIMARY", OrgID: 22, ShareKey: "A", Fte: fte,
		PayGroup: "X", PayorKey: "payor", Currency: "CNY", ValidFrom: payrollTime("2028-02-16")}
	return &payrollSubject{segment: segment, job: job, person: person, span: payrollQuantityMonth}
}

// payrollQuantitySlice 构造当前登录账套即拟核主核算账套的整组上下文，片内不再访问数据库。
func payrollQuantitySlice(s *payrollSubject, part orgfacts.Period) (*payrollSlice, *payrollBatch) {
	// 工资月属于名册会话，整组上下文只固定条件与拟核账套。
	b := &payrollBatch{rosterSession: &rosterSession{workSession: &workSession{Editor: roles.Editor{Actor: roles.Actor{BookID: payrollQuantityBook}}},
		span: payrollQuantityMonth}, request: &api.PersonnelPayrollQuery{Month: "2028-02"}, target: payrollQuantityBook}
	return &payrollSlice{data: newPayrollData(b), subject: s, part: part}, b
}

// payrollQuantityEmit 在可见片 emit 处投影并形成整组结论，返回可见行和统计。
func payrollQuantityEmit(t *testing.T, c *payrollSlice) ([]*api.PersonnelPayrollRow, perroll.Totals) {
	t.Helper()
	c.emit()
	totals, err := c.data.batch.conclude()
	if err != nil {
		t.Fatalf("整组结论失败 %v", err)
	}
	return c.data.batch.items, totals
}

// TestPERSlicesQuantityMissingBlocksAdoption 缺失 FTE 不得补零，须以既有受控缺版问题阻止整组采用。
func TestPERSlicesQuantityMissingBlocksAdoption(t *testing.T) {
	c, b := payrollQuantitySlice(payrollQuantityPrimary(""), payrollQuantityMonth)
	rows, _ := payrollQuantityEmit(t, c)
	// 缺值转待核：受控问题码进入整组清单，整组不可采用。
	if !slices.Contains(b.issues, "MISSING_VERSION") || b.adoptable() {
		t.Fatalf("缺失 FTE 未阻止采用，问题 %v，可采用 %v", b.issues, b.adoptable())
	}
	// 行保留原文空值并标记不可计薪，不以零回填。
	if len(rows) != 1 || rows[0].Fte != "" || !rows[0].NonPayable {
		t.Fatalf("缺失 FTE 的行被改写或可计薪 %+v", rows)
	}
}

// TestPERSlicesQuantityIllegalBlocksAdoption 负数、指数、超精度等非法数量与缺值同按受控缺版处理，不静默舍入。
func TestPERSlicesQuantityIllegalBlocksAdoption(t *testing.T) {
	for _, raw := range []string{"-1", "+1", "1e5", "01", "1.", ".5", "0.000000001", "100000000000000000000", "0x1", "abc", " 1", "1 "} {
		t.Run(raw, func(t *testing.T) {
			c, b := payrollQuantitySlice(payrollQuantityPrimary(raw), payrollQuantityMonth)
			rows, _ := payrollQuantityEmit(t, c)
			if !slices.Contains(b.issues, "MISSING_VERSION") || b.adoptable() {
				t.Fatalf("非法 FTE %q 未阻止采用，问题 %v，可采用 %v", raw, b.issues, b.adoptable())
			}
			// 非法原文原样保留供改正，不改写为其他数值。
			if len(rows) != 1 || rows[0].Fte != raw || !rows[0].NonPayable {
				t.Fatalf("非法 FTE %q 被改写为其他数值 %+v", raw, rows)
			}
		})
	}
}

// TestPERSlicesQuantityZeroCountsPerson 明示零是值：原样保留并按实际关系计人，不当作缺值。
func TestPERSlicesQuantityZeroCountsPerson(t *testing.T) {
	for _, raw := range []string{"0", "0.0", "0.00000000"} {
		t.Run(raw, func(t *testing.T) {
			c, b := payrollQuantitySlice(payrollQuantityPrimary(raw), payrollQuantityMonth)
			rows, totals := payrollQuantityEmit(t, c)
			if len(b.issues) != 0 || !b.adoptable() {
				t.Fatalf("明示零 %q 被当作缺值，问题 %v，可采用 %v", raw, b.issues, b.adoptable())
			}
			// 零原文保留，人员按实际关系计入。
			if len(rows) != 1 || rows[0].Fte != raw || totals.People != 1 {
				t.Fatalf("明示零 %q 未保留或未计人，行 %+v，统计 %+v", raw, rows, totals)
			}
		})
	}
}

// payrollQuantityLoan 构造丙店借调片 S3（2 月 20 至 22 日）及其引用的同一雇佣乙店主职段 S2，alter 改写任一侧条款。
func payrollQuantityLoan(alter func(child, parent *ent.HcmPerSegment)) (*payrollSubject, *ent.HcmPerSegment) {
	s := payrollQuantityPrimary("1")
	parent := s.segment
	parent.RevisionID, parent.OriginBookID = 901, payrollQuantityBook
	until, part := payrollTime("2028-02-23"), orgfacts.Period{From: "2028-02-20", Until: "2028-02-23"}
	child := &ent.HcmPerSegment{ID: 10, SegmentNo: "S3", EmploymentID: parent.EmploymentID, Kind: "SECONDMENT", ParentID: &parent.ID,
		OrgID: 33, ShareKey: "A", Fte: "1.0", PayGroup: "X", PayorKey: "payor", Currency: "CNY",
		ValidFrom: payrollTime("2028-02-20"), ValidUntil: &until, RevisionID: 902, OriginBookID: payrollQuantityBook}
	if alter != nil {
		alter(child, parent)
	}
	return &payrollSubject{segment: child, job: s.job, person: s.person, span: part}, parent
}

// payrollQuantityLoanSlice 把借调片放入整组上下文：父段记录、已批准原单和生效凭证已批量加载，
// 乙店核算范围已按门店缓存；authorized 决定父段所在乙店是否获权，子片所在丙店始终获权。
func payrollQuantityLoanSlice(s *payrollSubject, parent *ent.HcmPerSegment, authorized bool) (*payrollSlice, *payrollBatch) {
	c, b := payrollQuantitySlice(s, s.span)
	d := c.data
	d.parents[parent.ID] = parent
	d.revisions[parent.RevisionID] = &ent.HcmRevision{ID: parent.RevisionID, BookID: parent.OriginBookID, ApprovalState: "APPROVED"}
	d.effects[parent.RevisionID] = []*ent.HcmPerEffect{{RevisionID: parent.RevisionID, BookID: parent.OriginBookID}}
	books := []per.PrimaryBook{{BookID: payrollQuantityBook, Period: payrollQuantityMonth}}
	d.accounts[uint32(parent.OrgID)] = payrollAccount{from: payrollQuantityMonth.From, primary: books, target: books}
	b.permits = []rosterPermit{{Row: scopeproof.Row{Key: payrollStore(s.segment)}, Period: payrollQuantityMonth}}
	if authorized {
		// 父段所在门店另按同一授权覆盖整月。
		b.permits = append(b.permits, rosterPermit{Row: scopeproof.Row{Key: payrollStore(parent)}, Period: payrollQuantityMonth})
	}
	return c, b
}

// payrollQuantityLoanEmit 构造借调片，经父段可见性核对后在 emit 处投影并形成整组结论。
func payrollQuantityLoanEmit(t *testing.T, alter func(child, parent *ent.HcmPerSegment), authorized bool) (*payrollSlice, *payrollBatch, []*api.PersonnelPayrollRow) {
	t.Helper()
	subject, parent := payrollQuantityLoan(alter)
	c, b := payrollQuantityLoanSlice(subject, parent, authorized)
	c.checkParent()
	rows, _ := payrollQuantityEmit(t, c)
	return c, b, rows
}

// payrollQuantityMismatches 逐一改写父段或子段的一项条款，构造借调父子段不一致。
var payrollQuantityMismatches = []struct {
	name  string                                 // 子用例名
	alter func(child, parent *ent.HcmPerSegment) // 改写任一侧条款
}{
	{"父段份额键", func(child, parent *ent.HcmPerSegment) { parent.ShareKey = "B" }},
	{"子段份额键", func(child, parent *ent.HcmPerSegment) { child.ShareKey = "B" }},
	{"父段数量", func(child, parent *ent.HcmPerSegment) { parent.Fte = "0.5" }},
	{"子段数量", func(child, parent *ent.HcmPerSegment) { child.Fte = "2" }},
	{"父段数量缺值", func(child, parent *ent.HcmPerSegment) { parent.Fte = "" }},
	{"父段数量非法", func(child, parent *ent.HcmPerSegment) { parent.Fte = "1e0" }},
	{"父段工资组", func(child, parent *ent.HcmPerSegment) { parent.PayGroup = "Y" }},
	{"子段工资组", func(child, parent *ent.HcmPerSegment) { child.PayGroup = "Y" }},
	{"父段发薪方", func(child, parent *ent.HcmPerSegment) { parent.PayorKey = "other" }},
	{"子段发薪方", func(child, parent *ent.HcmPerSegment) { child.PayorKey = "other" }},
	{"父段币种", func(child, parent *ent.HcmPerSegment) { parent.Currency = "USD" }},
	{"子段币种", func(child, parent *ent.HcmPerSegment) { child.Currency = "USD" }},
}

// TestPERSlicesQuantityParentTermsMismatch 已获权的借调父段与子段在份额键、数量、工资组、发薪方或币种上
// 任一不一致时，须以受控缺版阻止整组采用。
func TestPERSlicesQuantityParentTermsMismatch(t *testing.T) {
	for _, tc := range payrollQuantityMismatches {
		t.Run(tc.name, func(t *testing.T) {
			_, b, rows := payrollQuantityLoanEmit(t, tc.alter, true)
			if !slices.Contains(b.issues, "MISSING_VERSION") || b.adoptable() {
				t.Fatalf("%s 不一致未阻止采用，问题 %v，可采用 %v", tc.name, b.issues, b.adoptable())
			}
			// 父段已获权，行保留但不可计薪。
			if len(rows) != 1 || !rows[0].NonPayable {
				t.Fatalf("%s 不一致的行可计薪 %+v", tc.name, rows)
			}
		})
	}
}

// TestPERSlicesQuantityParentEquivalentDecimals 父段与子段的数量按数值比较，等值小数写法合法且不阻止采用。
func TestPERSlicesQuantityParentEquivalentDecimals(t *testing.T) {
	for _, pair := range [][2]string{{"1", "1.0"}, {"1.00", "1"}, {"0.5", "0.50000000"}, {"0.50000000", "0.5"}, {"0", "0.0"}} {
		t.Run(pair[0]+"/"+pair[1], func(t *testing.T) {
			alter := func(child, parent *ent.HcmPerSegment) { parent.Fte, child.Fte = pair[0], pair[1] }
			_, b, rows := payrollQuantityLoanEmit(t, alter, true)
			if len(b.issues) != 0 || !b.adoptable() {
				t.Fatalf("等值小数 %v 被误判，问题 %v，可采用 %v", pair, b.issues, b.adoptable())
			}
			// 父段已获权且条款一致，行带出原段号。
			if len(rows) != 1 || rows[0].ParentSegment != "S2" {
				t.Fatalf("等值小数 %v 未带出获权父段 %+v", pair, rows)
			}
		})
	}
}

// TestPERSlicesQuantityParentUnauthorizedHidden 父段未获权时不得成为本片来源：不带出原段号，也不以问题码暴露父段条款。
func TestPERSlicesQuantityParentUnauthorizedHidden(t *testing.T) {
	// 父段条款与子段不一致，若对未获权父段做条款核对，问题码会泄露其内容。
	alter := func(child, parent *ent.HcmPerSegment) { parent.Fte, parent.PayGroup = "9", "Y" }
	c, b, rows := payrollQuantityLoanEmit(t, alter, false)
	// 只标记整组不完整，不留下父段的原段号或问题码。
	if !b.incomplete || b.adoptable() || len(b.issues) != 0 || c.parent != nil {
		t.Fatalf("父段未获权时放行或泄露，不完整 %v，问题 %v，父段 %v", b.incomplete, b.issues, c.parent)
	}
	if len(rows) != 1 || rows[0].ParentSegment != "" {
		t.Fatalf("父段未获权时泄露原段号 %+v", rows)
	}
}
