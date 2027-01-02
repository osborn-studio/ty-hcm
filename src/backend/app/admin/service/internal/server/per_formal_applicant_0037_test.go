// 共用真实入职入口建档。每人均有本人账号、原图、核验、审批与亲验。
package server_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
)

// formalApplicant0037 不指定时按调用次序生成不同的合成员工，第一人为默认全职占编。
type formalApplicant0037 struct {
	Existing  int64  // 同一前置先前正式入职的人员，按已核证件和原账号重验
	Company   string // 本次核准雇主，默认 co1
	Entry     string // 本次入职日，默认前置约定日期
	Relation  string // FULL_TIME、PART_TIME、INTERN 或 LABOR
	TrialDays int    // 试用止日相对入职日的自然日数，零表示无试用
	Exempt    bool   // 仅允许核准的劳务主岗免占
	Reason    string // 免占原因随安排密封
	Subject   string // 本次核验后的独立登记键
	Login     string // 本人账号
	Name      string // 合成姓名
	Identity  string // 合成证件号码
	Phone     string // 合成手机号码
	Bank      string // 开户行
	Card      string // 本人卡号，可用同卡复核两份档案
}

// default0037 不覆盖明确给定的合成原值。
func default0037(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}

// applicant0037 年月日和校验位来自同一套合成证件样本，历次账号和姓名分开。
func (a formalApplicant0037) applicant0037(n int) formalApplicant0037 {
	a.Company = default0037(a.Company, "co1")
	a.Relation = default0037(a.Relation, "FULL_TIME")
	a.Subject = default0037(a.Subject, fmt.Sprintf("verified-joiner-%d", n))
	a.Login = default0037(a.Login, fmt.Sprintf("joiner%d", n))
	a.Name = default0037(a.Name, fmt.Sprintf("合成姓名%c", '一'+rune(n-1)))
	a.Phone = default0037(a.Phone, fmt.Sprintf("+86139%08d", n-1))
	a.Bank = default0037(a.Bank, "合成银行")
	a.Card = default0037(a.Card, fmt.Sprintf("%012d", 12345677+n))
	a.Identity = default0037(a.Identity, document0037(n))
	return a
}

// document0037 按居民身份证校验位算法填充固定测试地区和生日后的顺序号。
func document0037(n int) string {
	return residentNumber(fmt.Sprintf("99000020000229%03d", n))
}

// residentNumber 给 17 位虚构本体码补上正确的校验码。本体码用不存在的地区，不会对上真人。
func residentNumber(body string) string {
	sum := 0
	for i, weight := range []int{7, 9, 10, 5, 8, 4, 2, 1, 6, 3, 7, 9, 10, 5, 8, 4, 2} {
		sum += int(body[i]-'0') * weight
	}
	return body + string("10X98765432"[sum%11])
}

// details0037 本人填写和随后的七项核实始终对应同一份姓名、证件和银行卡。
func (a formalApplicant0037) details0037() map[string]string {
	return map[string]string{"name": a.Name, "phone": a.Phone, "identity.kind": "CN_ID", "identity.number": a.Identity, "bank.name": a.Bank, "bank.number": a.Card}
}

// terms0037 只有劳务免占可带非空说明，校验由真实发单流程执行；试用止日按入职日推算。
func (x *formal0037) terms0037() per.EntryTerms {
	a := x.person
	p := per.EntryTerms{Company: a.Company, Store: 4001, Position: x.position, Start: x.day, Employment: a.Relation,
		NoProbation: a.TrialDays == 0, Supervisor: x.supervisor, Seat: "COUNT", ExemptReason: a.Reason, PayGroup: "pay2", Amount: "6300"}
	// 试用止日按入职日加上约定天数推算，无试用时保持空值。
	if a.TrialDays > 0 {
		start, err := time.Parse(time.DateOnly, x.day)
		if err == nil {
			p.ProbationEnd = start.AddDate(0, 0, a.TrialDays).Format(time.DateOnly)
		}
	}
	// 正式发单只接受实际关系代码。
	if p.Employment == "FULL_TIME" {
		p.Employment = "FULL"
	}
	if a.Exempt {
		p.Seat = "EXEMPT"
	}
	return p
}

// employ0037 复用实际启用上级。返回按新建档案和雇佣关系核实的工作，便于后续真实办理。
func (x *formal0037) employ0037(t *testing.T, applicant formalApplicant0037) *ent.HcmPerEmployment {
	t.Helper()
	x.prepareApplicant0037(t, applicant)
	d := x.register0037(t)
	r := x.db.Client.HcmRevision.GetX(x.ctx, d.RevisionID)
	if r.SubjectKey == nil || *r.SubjectKey != "4001" || *r.SubjectKey == d.SubjectKey || string(r.Payload) != "{}" {
		t.Fatal("发单伪造来源或预建档案")
	}
	if x.prior == nil {
		require.Nil(t, d.PersonID)
	} else {
		require.Equal(t, &x.prior.person.ID, d.PersonID)
	}
	t.Log("无旧来源发单完成")
	// 已启用的雇主分别拥有唯一的公司号段。
	require.Len(t, x.db.Client.HcmPerSeries.Query().AllX(x.ctx), len(x.companies))
	x.checker.call(t, approvalPath+"desk", object{"tab": "pending"}, 200)
	v, ap := x.approve0037(t, d)
	return x.arrive0037(t, v, ap)
}

// prepareApplicant0037 首次先经真实启用，后续同日或异日分别提交独立申请。
func (x *formal0037) prepareApplicant0037(t *testing.T, a formalApplicant0037) {
	t.Helper()
	x.manager0037(t)
	x.person = a.applicant0037(x.people + 1)
	x.existing0037(t)
	x.day = default0037(a.Entry, x.firstDay)
	if x.person.Company == "co2" && x.companies["co2"] == nil {
		x.secondCompany0037(t)
	}
	c := x.companies[x.person.Company]
	require.NotNil(t, c)
	x.post, x.position = c.post, c.position
}

// TestPER0037FormalTeam 不同公司使用独立号段，姓名、证件和雇佣归属不同，可以有相同的本人卡号。
func TestPER0037FormalTeam(t *testing.T) {
	x := startFormal0037(t)
	a := x.employ0037(t, formalApplicant0037{Card: "000012345678"})
	b := x.employ0037(t, formalApplicant0037{Company: "co2", Card: "000012345678"})
	require.Equal(t, "co1", a.EmployerKey)
	require.Equal(t, "co2", b.EmployerKey)
	require.NotEqual(t, a.ID, b.ID)
	require.NotEqual(t, a.PersonID, b.PersonID)
	require.Equal(t, a.OriginBookID, b.OriginBookID)
}

// TestPER0037FormalTypes 劳务、兼职、实习均从核准的安排生效，只有明确免占的劳务例外。
func TestPER0037FormalTypes(t *testing.T) {
	x := startFormal0037(t)
	first := x.employ0037(t, formalApplicant0037{Relation: "LABOR", Exempt: true, Reason: reason0037})
	second := x.employ0037(t, formalApplicant0037{Relation: "PART_TIME"})
	third := x.employ0037(t, formalApplicant0037{Relation: "INTERN"})
	require.Equal(t, "LABOR", first.RelationKind)
	require.Equal(t, "PART_TIME", second.RelationKind)
	require.Equal(t, "INTERN", third.RelationKind)
	// 同一套正式配置下每份工作须回查各自的生效指令。
	for _, j := range []*ent.HcmPerEmployment{first, second, third} {
		require.Equal(t, fmt.Sprintf("PER-ENTRY-%d", j.RevisionID), j.RelationProof)
	}
	// 企业时刻单独推进，原入职日不跟着变。
	x.choose0037(t, first.ValidFrom.AddDate(0, 0, 1).Format("2006-01-02"))
	require.Equal(t, first.ValidFrom.AddDate(0, 0, 1).Format("2006-01-02"), x.today0037())
	x.choose0037(t, first.ValidFrom.AddDate(0, 0, 3).Format("2006-01-02"))
	require.Equal(t, first.ValidFrom.AddDate(0, 0, 3).Format("2006-01-02"), x.today0037())
}
