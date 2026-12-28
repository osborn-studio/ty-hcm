// 直接入职与调动依据保留原批准正文，按业务版本绑定同一行和生效回执。
package perstore

import (
	"encoding/json"
	"reflect"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// PayrollOrigin 由办理事务冻结的原单、责任政策和实际任职定位。
type PayrollOrigin struct {
	Schema       string `json:"schema"`         // 办理类别
	Version      int    `json:"proofVersion"`   // 格式版本
	Tenant       int64  `json:"tenantId"`       // 企业
	Job          string `json:"jobNo"`          // 接收工作
	Segment      int64  `json:"segmentId"`      // 接收段主键
	Prior        int64  `json:"priorSegmentId"` // 异动原段
	Revision     int64  `json:"basisRevision"`  // 终审修订
	From         string `json:"validFrom"`      // 生效日
	Until        string `json:"validUntil"`     // 批准时的上界
	Evidence     string `json:"evidence"`       // 采用凭据
	Policy       int64  `json:"policyId"`       // 职责政策
	Key          string `json:"policyKey"`      // 政策号
	Edition      int64  `json:"policyVersion"`  // 政策版本
	Approval     string `json:"policyApproval"` // 独立核准
	System       string `json:"claimSystem"`    // 来源系统
	Claim        string `json:"claimKey"`       // 受理原号
	ClaimVersion string `json:"claimVersion"`   // 受理版
	ClaimDigest  string `json:"claimDigest"`    // 原单摘要
}

// payrollStamp 逐行的类别和对象也纳入正文摘要。
type payrollStamp struct {
	PayrollOrigin
	Kind   string `json:"basisKind"`   // 依据类别
	Object string `json:"basisObject"` // 核准对象
}

// directBasis 亲验只存在于直接入职。
type directBasis struct {
	payrollStamp
	entryBasis
}

// moveBasis 目标岗位只能来自原调动、支援或兼岗审批。
type moveBasis struct {
	payrollStamp
	TermProof
}

// Stamp 校验原件后按正式格式重新编码，不修改共用政策对象。
func (o PayrollOrigin) Stamp(row *ent.HcmPerBasisCreate, p *ent.HcmPerPolicy, kind, key string) error {
	if o.Schema == "" {
		row.SetFacts(p.Spec).SetDigest(p.Digest)
		return nil
	}
	s := payrollStamp{PayrollOrigin: o, Kind: kind, Object: key}
	raw, err := s.encode(p.Spec)
	if err != nil {
		return err
	}
	return s.save(row, raw)
}

// encode 两种来源保留各自的固定字段，不能混用到岗和异动正文。
func (s payrollStamp) encode(spec []byte) ([]byte, error) {
	if s.Schema == "DIRECT" {
		v := directBasis{payrollStamp: s}
		if decode(spec, &v.entryBasis) != nil {
			return nil, errPayrollInvalid
		}
		return json.Marshal(v)
	}
	v := moveBasis{payrollStamp: s}
	if s.Schema != "MOVE" || decode(spec, &v.TermProof) != nil {
		return nil, errPayrollInvalid
	}
	return json.Marshal(v)
}

// save 规范化后登记正文及其对应标识。
func (s payrollStamp) save(row *ent.HcmPerBasisCreate, raw []byte) error {
	body, err := normalizedSpec(raw)
	if err != nil {
		return err
	}
	row.SetProofSchema(s.Schema).SetFacts(body).SetDigest(digest(body))
	return nil
}

// matches 核准期限可因后续异动提前结束，不能越过原上界。
func (s payrollStamp) matches(r *ent.HcmPerBasis) bool {
	if s.Version != 1 || s.Schema != r.ProofSchema || s.Tenant != r.TenantID || s.Revision != r.RevisionID || s.Segment != r.SegmentID {
		return false
	}
	if s.Kind != r.Kind || s.Object != r.ObjectKey || s.Evidence != r.Evidence || s.Key != r.SourceKey || s.Edition != r.SourceVersion {
		return false
	}
	return s.covers(r)
}

// covers 以核准的业务日起止核对本行。
func (s payrollStamp) covers(r *ent.HcmPerBasis) bool {
	if s.From != r.ValidFrom.Format(time.DateOnly) || s.Policy <= 0 || s.Approval == "" || s.Claim == "" || len(s.ClaimDigest) != 64 {
		return false
	}
	if s.Until == "" {
		return true
	}
	end, err := time.Parse(time.DateOnly, s.Until)
	return err == nil && r.ValidUntil != nil && !r.ValidUntil.After(end)
}

// readCurrentProof 重新编码核对固定结构和摘要，包括嵌套的目标岗位。
func readCurrentProof(r *ent.HcmPerBasis) (payrollProof, error) {
	var p payrollProof
	if r.ProofSchema == "DIRECT" {
		var v directBasis
		if decode(r.Facts, &v) != nil || !v.validExemption() || v.Prior != 0 || !v.valid(r, v) {
			return p, errPayrollInvalid
		}
		p.entry, p.exempt, p.origin = v.EntryProof, v.ExemptRef, &v.PayrollOrigin
	} else {
		// 新任职不能携带另一份入职凭据。
		var v moveBasis
		if r.ProofSchema != "MOVE" || decode(r.Facts, &v) != nil || !legacyPayrollTarget(v.Target) || v.Prior <= 0 || !v.valid(r, v) {
			return p, errPayrollInvalid
		}
		p.entry, p.term, p.origin = v.Target.EntryProof, &v.TermProof, &v.PayrollOrigin
	}
	return p, nil
}

// valid 不能靠改标识或漏掉零值字段把旧件当成新的批准件。
func (s payrollStamp) valid(r *ent.HcmPerBasis, v any) bool {
	raw, err := json.Marshal(v)
	if err != nil || !s.matches(r) {
		return false
	}
	spec, err := normalizedSpec(raw)
	return err == nil && digest(spec) == r.Digest
}

// checkCurrent 新版每行绑定同一工作、来源和同一份实际批准内容。
func (c *payrollCheck) checkCurrent(r *ent.HcmPerBasis, p payrollProof) error {
	if c.current == nil {
		c.current = &p
	}
	if !reflect.DeepEqual(*c.current, p) || p.origin.Job != c.job.EmploymentNo || r.RevisionID != c.seg.RevisionID || r.Evidence != c.seg.ProofRef {
		return errPayrollInvalid
	}
	if p.term == nil {
		if c.job.RevisionID != r.RevisionID || c.job.RelationProof != r.Evidence || c.seg.Kind != "PRIMARY" {
			return errPayrollInvalid
		}
		return nil
	}
	return c.checkTarget(*p.term)
}

// checkTarget 免占必须是本段核准的劳务原因，兼职和支援还需与实际份额一致。
func (c *payrollCheck) checkTarget(t TermProof) error {
	d := t.Target
	if d.SeatExempt != c.seg.SeatExempt || !reflect.DeepEqual(d.ExemptRef, c.seg.ExemptRef) {
		return errPayrollInvalid
	}
	if !(entryBasis{EntryProof: d.EntryProof, SeatExempt: d.SeatExempt, ExemptRef: d.ExemptRef}).validExemption() {
		return errPayrollInvalid
	}
	if t.Company == c.job.EmployerKey && t.Job != c.job.EmploymentNo {
		return errPayrollInvalid
	}
	if (t.Axis == "SECONDMENT" || t.Axis == "PART_TIME") && (t.Share != c.seg.ShareKey || t.Amount != c.seg.Fte) {
		return errPayrollInvalid
	}
	return nil
}

// currentTerm 允许经正式原单核准的同店兼岗，仍须匹配实际工作和生效日。
func (c *payrollCheck) currentTerm(t TermProof) error {
	book, ok := payrollID(t.Book)
	if !ok || book != c.seg.OriginBookID || t.Day != c.seg.ValidFrom.Format(time.DateOnly) || t.Authority != "LOCAL" || !keys(t.Company, t.Job, t.Store, t.Owner) {
		return errPayrollInvalid
	}
	if t.Axis == "SECONDMENT" && (c.seg.ParentID == nil || t.ParentSegment == "" || t.ParentOccupancy == "") {
		return errPayrollInvalid
	}
	return c.termAxis(t)
}
