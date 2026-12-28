// 工资依据正文只接受严格批准结构及规范化后的服务端摘要。
package perstore

import (
	"strconv"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// payrollProof 保存入职正文或异动正文中的实际接收信息。
type payrollProof struct {
	// 入职或接收方字段
	origin *PayrollOrigin // 正式核准来源
	entry  EntryProof
	exempt *int64 // 入职批准的独立免占依据
	// 非入职时的异动顶层原单
	term *TermProof
}

// checkRow 逐行核对关联、版本、正文摘要及实际任职字段。
func (c *payrollCheck) checkRow(row *ent.HcmPerBasis) {
	// 身份、版本和类型分别记录，前一项失败不中止后续核对。
	c.add(row, c.rowIdentity(row))
	c.add(row, c.rowVersion(row))
	c.add(row, c.rowKind(row))
	if row.ProofSchema == "OPENING" {
		c.add(row, c.checkOpening(row))
		return
	}
	// 摘要核对通过后才解析正文，解析失败不再核对正文内容。
	proof, err := readPayrollProof(row)
	if err != nil {
		c.add(row, err)
		return
	}
	if !proof.sameExemption(c.seg) {
		c.add(row, errPayrollInvalid)
	}
	c.proofs[row] = proof.entry
	c.add(row, c.proofVersion(row, proof))
	c.add(row, c.proofAssignment(proof.entry))
	c.add(row, c.proofSource(row, proof))
}

// rowIdentity 防止依据借给其他企业、账套或任职段。
func (c *payrollCheck) rowIdentity(row *ent.HcmPerBasis) error {
	if row.TenantID != c.seg.TenantID || row.OriginBookID != c.seg.OriginBookID || row.SegmentID != c.seg.ID {
		return errPayrollInvalid
	}
	return nil
}

// rowVersion 缺少来源、版本、修订、凭证或摘要均属于缺版。
func (c *payrollCheck) rowVersion(row *ent.HcmPerBasis) error {
	if row.SourceKey == "" || row.SourceVersion <= 0 || row.RevisionID <= 0 || row.Evidence == "" || row.Digest == "" {
		return ErrPayrollMissing
	}
	return nil
}

// rowKind 拒绝未纳入工资核对契约的类型和职责。
func (c *payrollCheck) rowKind(row *ent.HcmPerBasis) error {
	switch row.Kind {
	case "ORG", "POSITION", "QUOTA", "PAY_GROUP", "COST":
		return nil
	case "RESPONSIBILITY":
		switch row.ObjectKey {
		case "EMPLOYER", "PAYOR", "WORKSITE", "OPERATOR", "DECLARANT", "LEGAL":
			return nil
		}
		return errPayrollInvalid
	}
	return errPayrollInvalid
}

// readPayrollProof 先核规范化摘要，再严格解析平面或嵌套批准件。
func readPayrollProof(row *ent.HcmPerBasis) (payrollProof, error) {
	// 直接以同一条原件的标识裁定，不能通过单独传入的版本把新版正文降为旧版。

	body, err := normalizedSpec(row.Facts)
	if err != nil || digest(body) != row.Digest {
		return payrollProof{}, errPayrollInvalid
	}
	// 入职为平面 EntryProof，调动及借调为带 Target 的嵌套结构，均按严格字段解析。
	if row.ProofSchema != "" && row.ProofSchema != "LEGACY" {
		return readCurrentProof(row)
	}
	var entry entryBasis
	if decode(row.Facts, &entry) == nil && entry.validExemption() {
		return payrollProof{entry: entry.EntryProof, exempt: entry.ExemptRef}, nil
	}
	var term TermProof
	if decode(row.Facts, &term) != nil || !legacyPayrollTarget(term.Target) {
		return payrollProof{}, errPayrollInvalid
	}
	return payrollProof{entry: term.Target.EntryProof, term: &term}, nil
}

// legacyPayrollTarget 原调动和支援的接收行没有独立的入职凭据，禁止混用两套正文。
func legacyPayrollTarget(d *TransferTarget) bool {
	return d != nil && d.Service == "" && d.Authority == "" && d.Org == "" && d.Attendance == "" && d.State == "" &&
		d.Revision == "" && d.Source == "" && d.Version == "" && d.Book == "" && d.Arrival == ""
}

// proofVersion 按真实批准件类型核对原单及生效版本。
func (c *payrollCheck) proofVersion(row *ent.HcmPerBasis, proof payrollProof) error {
	if proof.term != nil {
		if proof.origin != nil {
			return c.currentTerm(*proof.term)
		}
		return c.termVersion(*proof.term)
	}
	return c.entryVersion(row, proof.entry)
}

// entryVersion 批准件的原始来源版本与依据行的批准政策修订各自核对，二者独立不强求等值。
func (c *payrollCheck) entryVersion(row *ent.HcmPerBasis, p EntryProof) error {
	if p.Source == "" || p.Version == "" || p.Revision == "" || p.Arrival == "" || p.Attendance == "" {
		return ErrPayrollMissing
	}
	// 账套、原始来源版本和修订只接受规范正整数文本；依据行的批准政策修订已由 rowVersion 核正，二者独立不强求等值。
	book, bookOK := payrollID(p.Book)
	_, versionOK := payrollID(p.Version)
	revision, revisionOK := payrollID(p.Revision)
	if !bookOK || !versionOK || !revisionOK || book != c.seg.OriginBookID ||
		revision != row.RevisionID || p.Arrival != c.seg.ValidFrom.Format(time.DateOnly) {
		return errPayrollInvalid
	}
	if p.Service != "PER_ENTRY" || p.Authority != "LOCAL" || p.State != "ARRIVED" || !keys(p.Source, p.Attendance) {
		return errPayrollInvalid
	}
	return nil
}

// termVersion 调动和借调核对顶层原单，不读取接收方留空的入职版本。
func (c *payrollCheck) termVersion(t TermProof) error {
	if t.Book == "" || t.Company == "" || t.Job == "" || t.Store == "" || t.Day == "" || t.Owner == "" {
		return ErrPayrollMissing
	}
	book, ok := payrollID(t.Book)
	if !ok || book != c.seg.OriginBookID || t.Day != c.seg.ValidFrom.Format(time.DateOnly) ||
		t.Authority != "LOCAL" || t.Target.Store == t.Store || !keys(t.Company, t.Job, t.Store, t.Owner) {
		return errPayrollInvalid
	}
	return c.termAxis(t)
}

// termAxis 核对异动类型、实际任职种类及批准处理服务。
func (c *payrollCheck) termAxis(t TermProof) error {
	if t.Axis == "TRANSFER" {
		if c.seg.Kind == "PRIMARY" && t.Service == "PER_TRANSFER" {
			return nil
		}
		return errPayrollInvalid
	}
	// 调动以外的接收段只接受额外任职服务，任职种类须与异动轴一致。
	if t.Service != "PER_ADDITIONAL" {
		return errPayrollInvalid
	}
	if t.Axis == "SECONDMENT" && c.seg.Kind == "SECONDMENT" ||
		t.Axis == "PART_TIME" && c.seg.Kind == "PART_TIME" {
		return nil
	}
	return errPayrollInvalid
}

// proofAssignment 批准件的接收组织及任职字段必须等于实际落库值。
func (c *payrollCheck) proofAssignment(p EntryProof) error {
	org := p.Org
	if org == "" {
		org = p.Store
	}
	if p.Segment != c.seg.SegmentNo || org != strconv.FormatInt(c.seg.OrgID, 10) ||
		p.Company != c.job.EmployerKey || p.Relation != c.job.RelationKind || p.Position != c.seg.PositionKey ||
		p.Quota != c.seg.QuotaKey || p.Worksite != c.seg.WorksiteKey || p.Zone != c.seg.SiteZone {
		return errPayrollInvalid
	}
	return c.proofValues(p)
}

// proofValues 核对支付字段、六项主体及日历均有规范明确值。
func (c *payrollCheck) proofValues(p EntryProof) error {
	if p.PayGroup != c.seg.PayGroup || p.Payor != c.seg.PayorKey || p.Currency != c.seg.Currency ||
		!onboardCurrency(p.Currency) || !keys(p.Company, p.PayGroup, p.Payor, p.Worksite, p.Operator, p.Legal,
		p.Declarant, p.Calendar, p.Position, p.Quota, p.Zone) {
		return errPayrollInvalid
	}
	return nil
}

// proofSource 主版本对齐原段凭证，职责换版可采用独立来源。
func (c *payrollCheck) proofSource(row *ent.HcmPerBasis, proof payrollProof) error {
	if proof.origin != nil {
		return c.checkCurrent(row, proof)
	}
	if row.Kind == "RESPONSIBILITY" && row.RevisionID != c.seg.RevisionID {
		return nil
	}
	if row.RevisionID != c.seg.RevisionID || row.Evidence != c.seg.ProofRef {
		return errPayrollInvalid
	}
	if proof.term == nil && (c.job.RevisionID != c.seg.RevisionID || c.job.RelationProof != c.seg.ProofRef) {
		return errPayrollInvalid
	}
	return c.primaryContent(row)
}

// primaryContent 同一主版本的非成本行必须来自同一批准正文。
func (c *payrollCheck) primaryContent(row *ent.HcmPerBasis) error {
	if c.primarySource != "" && c.primarySource != row.SourceKey ||
		row.Kind != "COST" && c.primaryDigest != "" && c.primaryDigest != row.Digest {
		return errPayrollInvalid
	}
	c.primarySource = row.SourceKey
	if row.Kind != "COST" {
		c.primaryDigest = row.Digest
	}
	return nil
}

// payrollID 只接受规范正整数十进制文本。
func payrollID(raw string) (int64, bool) {
	id, err := strconv.ParseInt(raw, 10, 64)
	return id, err == nil && id > 0 && strconv.FormatInt(id, 10) == raw
}

// PayrollBasisVersion 原件与同一行的 proof_schema 必须由仓储同时装入。
type PayrollBasisVersion struct {
	Schema string           // 旧表无标识，新表默认 LEGACY
	Row    *ent.HcmPerBasis // 真实依据，包含原始正文和摘要
}

// CheckLegacyPayrollBasis 禁止将带其他标识的正文试读为旧入职或调动凭据。
func CheckLegacyPayrollBasis(job *ent.HcmPerEmployment, seg *ent.HcmPerSegment, versions []PayrollBasisVersion) error {
	rows := make([]*ent.HcmPerBasis, len(versions))
	for i, v := range versions {
		// 只接受原始未标记行和数据库明确标注的兼容行。
		if v.Schema != "" && v.Schema != "LEGACY" || v.Row != nil && v.Row.ProofSchema != "" && v.Row.ProofSchema != "LEGACY" {
			return errPayrollInvalid
		}
		rows[i] = v.Row
	}
	return CheckPayrollBasis(job, seg, rows)
}
