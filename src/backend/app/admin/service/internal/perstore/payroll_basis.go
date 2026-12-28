// 工资核算依据按真实批准件核对当前输出片的完整来源。
package perstore

import (
	"errors"
	"strconv"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

var (
	// ErrPayrollMissing 表示当前输出片缺少必需依据或批准版本。
	ErrPayrollMissing = errors.New("工资依据缺失")
	// ErrPayrollOverlap 表示同一受控对象具有重叠依据。
	ErrPayrollOverlap = errors.New("工资依据重叠")
	// ErrPayrollCost 表示成本依据缺失、重叠、非法或未足额分摊。
	ErrPayrollCost = errors.New("工资成本依据无效")
	// errPayrollInvalid 表示依据内容或关联不一致。
	errPayrollInvalid = errors.New("工资依据无效")
)

// payrollReference 描述一个当前段必须唯一具有的受控引用。
type payrollReference struct {
	// 依据类型
	kind string
	// 当前段实际对象
	object string
}

// payrollDuty 描述一项职责及其批准主体。
type payrollDuty struct {
	// 固定职责代码
	name string
	// 可由当前实体核对的主体值
	value string
}

// payrollCheck 汇集当前段的依据索引和独立核对问题。
type payrollCheck struct {
	// 当前真实雇佣
	job *ent.HcmPerEmployment
	// 当前任职段
	seg *ent.HcmPerSegment
	// 按类型索引的依据
	items map[string][]*ent.HcmPerBasis
	// 按职责索引的依据
	duties map[string][]*ent.HcmPerBasis
	// 逐行严格解析的批准件
	proofs  map[*ent.HcmPerBasis]EntryProof
	current *payrollProof // 直接入职或异动的共同核准来源
	opening *openingFacts // 同组所有启用依据的共同原件
	// 主版本共同来源
	primarySource string
	// 主版本非成本行的共同摘要
	primaryDigest string
	// 可合并报告的独立问题
	issues []error
}

// CheckPayrollBasis 核对当前输出片的完整任职批准依据。
func CheckPayrollBasis(job *ent.HcmPerEmployment, seg *ent.HcmPerSegment, rows []*ent.HcmPerBasis) error {
	if job == nil || seg == nil {
		return errPayrollInvalid
	}
	check := newPayrollCheck(job, seg)
	// 身份、逐行内容、必需引用和成本分别核对并汇总。
	check.subject()
	check.scan(rows)
	check.required()
	check.checkCosts()
	return errors.Join(check.issues...)
}

// newPayrollCheck 建立纯内存索引，不在依据循环中访问数据库。
func newPayrollCheck(job *ent.HcmPerEmployment, seg *ent.HcmPerSegment) *payrollCheck {
	return &payrollCheck{job: job, seg: seg, items: map[string][]*ent.HcmPerBasis{},
		duties: map[string][]*ent.HcmPerBasis{}, proofs: map[*ent.HcmPerBasis]EntryProof{}}
}

// subject 核对任职段与真实雇佣的稳定关联及主凭证。
func (c *payrollCheck) subject() {
	if c.job.TenantID <= 0 || c.job.ID <= 0 || c.job.TenantID != c.seg.TenantID ||
		c.seg.ID <= 0 || c.seg.OriginBookID <= 0 || c.seg.RevisionID <= 0 || c.seg.EmploymentID != c.job.ID {
		c.issues = append(c.issues, errPayrollInvalid)
	}
	if c.seg.ProofRef == "" {
		c.issues = append(c.issues, ErrPayrollMissing)
	}
}

// scan 索引全部上游已筛选的有效行，同时保留各自独立问题。
func (c *payrollCheck) scan(rows []*ent.HcmPerBasis) {
	for _, row := range rows {
		if row == nil {
			c.issues = append(c.issues, ErrPayrollMissing)
			continue
		}
		// 同一组只允许空标识和 LEGACY 等价，新格式不可混用。
		if rows[0] != nil && payrollSchema(row) != payrollSchema(rows[0]) {
			c.add(row, errPayrollInvalid)
		}
		c.items[row.Kind] = append(c.items[row.Kind], row)
		if row.Kind == "RESPONSIBILITY" {
			c.duties[row.ObjectKey] = append(c.duties[row.ObjectKey], row)
		}
		c.checkRow(row)
	}
	if c.opening != nil && c.primarySource != "" {
		c.issues = append(c.issues, errPayrollInvalid)
	}
}

// add 将成本行的任何核对失败同时归入成本问题码。
func (c *payrollCheck) add(row *ent.HcmPerBasis, err error) {
	if err == nil {
		return
	}
	if row != nil && row.Kind == "COST" {
		err = errors.Join(err, ErrPayrollCost)
	}
	c.issues = append(c.issues, err)
}

// required 核对四类单值引用和六项责任是否完整且唯一。
func (c *payrollCheck) required() {
	for _, ref := range c.references() {
		c.requireReference(ref)
	}
	for _, duty := range c.dutyValues() {
		c.requireDuty(duty)
	}
}

// references 从实际任职生成四类必需引用，不采用批准件自报对象。
func (c *payrollCheck) references() []payrollReference {
	org := strconv.FormatInt(c.seg.OrgID, 10)
	return []payrollReference{{"ORG", org}, {"POSITION", c.seg.PositionKey},
		{"QUOTA", c.seg.QuotaKey}, {"PAY_GROUP", c.seg.PayGroup}}
}

// requireReference 单值引用缺版与多项重叠分别报告。
func (c *payrollCheck) requireReference(ref payrollReference) {
	rows := c.items[ref.kind]
	// 实际任职缺少对象或没有任何版本均按缺版报告。
	if ref.object == "" || len(rows) == 0 {
		c.issues = append(c.issues, ErrPayrollMissing)
		return
	}
	// 已有版本时沿用统一口径，多于一个即属于重叠。
	if err := payrollSingle(rows); err != nil {
		c.issues = append(c.issues, err)
		return
	}
	// 唯一版本必须指向实际任职的对象，且对象键规范。
	if rows[0].ObjectKey != ref.object || !keys(ref.object) {
		c.issues = append(c.issues, errPayrollInvalid)
	}
}

// dutyValues 固定六项责任及其在当前批准件中的主体字段。
func (c *payrollCheck) dutyValues() []payrollDuty {
	return []payrollDuty{{"EMPLOYER", c.job.EmployerKey}, {"PAYOR", c.seg.PayorKey},
		{"WORKSITE", c.seg.WorksiteKey}, {"OPERATOR", ""}, {"DECLARANT", ""}, {"LEGAL", ""}}
}

// requireDuty 每项职责仅允许一个版本，主体值还必须明确。
func (c *payrollCheck) requireDuty(duty payrollDuty) {
	rows := c.duties[duty.name]
	// 缺版与重叠沿用单值引用的统一口径。
	if err := payrollSingle(rows); err != nil {
		c.issues = append(c.issues, err)
		return
	}
	// 批准件已解析但对应主体值为空，同样属于缺版。
	proof, ok := c.proofs[rows[0]]
	value := payrollDutyValue(proof, duty.name)
	if ok && value == "" {
		c.issues = append(c.issues, ErrPayrollMissing)
		return
	}
	// 未解析出批准件，或主体值与实际任职的固定主体不一致。
	if !ok || duty.value != "" && value != duty.value {
		c.issues = append(c.issues, errPayrollInvalid)
	}
}

// payrollSingle 要求指定依据恰好一个版本，分别报告缺版与重叠。
func payrollSingle(rows []*ent.HcmPerBasis) error {
	if len(rows) == 0 {
		return ErrPayrollMissing
	}
	if len(rows) != 1 {
		return ErrPayrollOverlap
	}
	return nil
}

// payrollDutyValue 按职责代码读取批准件中对应的主体值。
func payrollDutyValue(p EntryProof, duty string) string {
	switch duty {
	case "EMPLOYER":
		return p.Company
	case "PAYOR":
		return p.Payor
	case "WORKSITE":
		return p.Worksite
	// 以下三项主体只保存在批准件中，实际任职没有固定值。
	case "OPERATOR":
		return p.Operator
	case "DECLARANT":
		return p.Declarant
	case "LEGAL":
		return p.Legal
	}
	return ""
}

// payrollSchema 升级前的空标识只等同于旧版。
func payrollSchema(row *ent.HcmPerBasis) string {
	if row.ProofSchema == "" {
		return "LEGACY"
	}
	return row.ProofSchema
}
