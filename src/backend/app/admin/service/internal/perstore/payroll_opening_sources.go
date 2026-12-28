// 工资预览在已批量读取的原件上核对启用授权和逐类政策；不以正文自述代替数据库凭据。
package perstore

import (
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// Matches 整组采用回执、原件、批准记录及任职必须指向同一来源。旧格式不能冒充启用。
func (a *OpeningPayrollSources) Matches(rows []*ent.HcmPerBasis, effects []*ent.HcmPerEffect) bool {
	if len(rows) == 0 {
		return false
	}
	// 非启用原单的待核、缺回执仍由原有来源校验分别判断。
	if len(effects) != 1 || effects[0].SourceKind != "OPENING" {
		return rows[0].ProofSchema != "OPENING"
	}
	e := effects[0]
	f, err := readOpeningFacts(rows[0])
	if err != nil || a == nil || !a.sameGroup(f, e) || !a.sameReview(f) {
		return false
	}
	// 核对各行各自的来源，再核对配套政策间的引用。
	var set openingPolicySet
	for _, r := range rows {
		row, err := readOpeningFacts(r)
		if err != nil || !set.add(row, a.policies[row.Policy]) {
			return false
		}
	}
	return set.valid(f, a.posts[f.Post], a.policies[f.Enable])
}

// sameGroup 名单按真实受理组独立生效，原件行号和业务修订均须相符。
func (a *OpeningPayrollSources) sameGroup(f openingFacts, e *ent.HcmPerEffect) bool {
	g, l := a.groups[f.Group], a.lines[f.Line]
	if g == nil || l == nil || g.Digest != f.GroupDigest || g.BatchID != l.BatchID || l.GroupID != g.ID || l.CompanyKey != f.Company {
		return false
	}
	if l.RevisionID == nil || *l.RevisionID != f.Revision || l.ReviewID == nil || *l.ReviewID != f.Review || l.CaseID == nil {
		return false
	}
	return l.BookID == f.Book && f.received(e)
}

// received 同一名单组可有多个镜像，各行和生效回执使用本账套的原件。
func (f openingFacts) received(e *ent.HcmPerEffect) bool {
	return e.SourceSystem == "PER" && e.SourceVersion == "1" && e.BookID == f.Book &&
		e.RevisionID == f.Revision && e.Digest == f.GroupDigest && e.ResultRef == fmt.Sprintf("group:%d", f.Group)
}

// sameReview 核对人、经办人、两次命令及原始核准摘要相互独立且一致。
func (a *OpeningPayrollSources) sameReview(f openingFacts) bool {
	r, l := a.reviews[f.Review], a.lines[f.Line]
	if r == nil || r.BookID != f.Book || r.RevisionID != f.Revision || r.ProofID == nil || r.DecidedAt == nil {
		return false
	}
	if l.CommandID == nil || *l.CommandID != r.CommandID || r.CommandID == f.Check || r.CheckCommandID == nil || *r.CheckCommandID != f.Check {
		return false
	}
	proof := a.evidence[*r.ProofID]
	if proof == nil || proof.Digest != f.Proof || !independentOpening(r, proof) {
		return false
	}
	return f.authorized(proof.Basis, l)
}

// independentOpening 两人须由不同成员、绑定、自然人作出原始决定。
func independentOpening(r *ent.HcmPerReview, p *ent.HcmPerEvidence) bool {
	if p == nil || p.BookID != r.BookID || p.RevisionID != r.RevisionID || p.CommandID != *r.CheckCommandID {
		return false
	}
	return r.CheckMemberID != nil && r.MemberID != p.MemberID && *r.CheckMemberID == p.MemberID &&
		r.CheckBindingID != nil && r.BindingID != p.BindingID && *r.CheckBindingID == p.BindingID &&
		r.CheckActorKey != nil && r.ActorKey != p.ActorKey && *r.CheckActorKey == p.ActorKey
}

// authorized 由持久化镜像重算当时核准的摘要，不能拿同组其他公司或门店的授权替代。
func (f openingFacts) authorized(data []byte, l *ent.HcmPerImportLine) bool {
	var record struct {
		Group   int64         `json:"group"`
		Mirrors []mirrorProof `json:"mirrors"`
	}
	if decode(data, &record) != nil || record.Group != f.Group {
		return false
	}
	raw, err := json.Marshal(record.Mirrors)
	if err != nil || digest(raw) != f.Proof {
		return false
	}
	// 同组的多个账套只取属于本工作原单的决定。
	for _, m := range record.Mirrors {
		if m.Ref.Book == f.Book && m.Ref.Revision == f.Revision && m.Ref.Group == f.Group && m.Ref.Tenant == f.Tenant && m.Ref.Case == *l.CaseID {
			return f.covers(m, l.ItemID)
		}
	}
	return false
}

// covers 原行、提交授权及核对授权应共同覆盖本次启用范围。
func (f openingFacts) covers(m mirrorProof, item int64) bool {
	area := MirrorArea{Book: f.Book, Company: f.Company, Store: f.Org}
	if m.Maker.Action != "enroll_submit" || m.Checker.Action != "enroll_check" || m.Maker.Basis == "" || m.Checker.Basis == "" {
		return false
	}
	if !slices.Contains(m.Maker.Areas, area) || !slices.Contains(m.Checker.Areas, area) {
		return false
	}
	for _, line := range m.Lines {
		if line.Line == f.Line && line.Item == item && slices.Contains(line.Areas, area) {
			return true
		}
	}
	return false
}

// openingPolicySet 每类政策独立择取，不允许借用同类第二份原件。
type openingPolicySet struct {
	post, pay, duty *ent.HcmPerPolicy // 岗位、工资、责任
}

// add 每个主岗按相应对象的实际核准版还原政策组。
func (s *openingPolicySet) add(f openingFacts, p *ent.HcmPerPolicy) bool {
	if p == nil || p.Digest != f.PolicyDigest || p.PolicyKey != f.Key || p.RevisionNo != f.Edition || p.ApprovalRef != f.Approval {
		return false
	}
	var slot **ent.HcmPerPolicy
	switch f.Kind {
	case "ORG", "POSITION", "QUOTA":
		slot = &s.post
	case "PAY_GROUP":
		slot = &s.pay
	// 成本和六项责任共享同一份核准的责任政策。
	case "COST", "RESPONSIBILITY":
		slot = &s.duty
	default:
		return false
	}
	if *slot != nil && *slot != p {
		return false
	}
	*slot = p
	return true
}

// valid 校验政策的批准日、业务范围和配套版本，重新还原职责及成本。
func (s openingPolicySet) valid(f openingFacts, v *ent.HcmPerPostVersion, enable *ent.HcmPerPolicy) bool {
	if !f.postMatches(v, s.post) || !f.enabled(enable) || !f.approved(s.duty) || !f.approved(s.pay) {
		return false
	}
	q := Lookup{Store: fmt.Sprint(f.Org)}
	duty, err := q.dutyFacts(s.duty, s.pay)
	if err != nil {
		return false
	}
	// 仅从本次工作和已核准政策还原正文的职责部分。
	spec, err := parseApproval(s.pay.Spec)
	if err != nil || spec.pay == nil || spec.pay.Group != f.GroupKey || duty.Zone != f.Zone {
		return false
	}
	r := OnboardRows{OrgID: v.OrgID, Company: v.EmployerKey, Relation: f.Relation, Position: v.PositionKey, Quota: v.QuotaKey, Zone: f.Zone}
	return f.openingDuties == openingTerms(r, duty.EntryProof)
}

// approved 原件仍须覆盖启用日并保有核准凭据，不按日后改名追认。
func (f openingFacts) approved(p *ent.HcmPerPolicy) bool {
	if p == nil || p.DecisionAt == nil || p.CheckerBindingID == nil || p.MakerBindingID == nil || *p.MakerBindingID == *p.CheckerBindingID {
		return false
	}
	if p.ValidFrom.Format(time.DateOnly) > f.From || p.ValidUntil != nil && p.ValidUntil.Format(time.DateOnly) <= f.From {
		return false
	}
	// 复用与双人发布相同的规范化和严格字段白名单。
	v := policyVersion{spec: string(p.Spec), digest: p.Digest, approvalRef: p.ApprovalRef}
	spec, err := parseApproval(p.Spec)
	return err == nil && v.hasEvidence() && spec.Company == f.Company && slices.Contains(spec.Books, f.Book) && slices.Contains(spec.Units, f.Org)
}

// enabled 启用首日取企业核准版本，不以历史入职日或打卡日期替代。
func (f openingFacts) enabled(p *ent.HcmPerPolicy) bool {
	if !f.approved(p) || p.RevisionNo != f.EnabledVersion {
		return false
	}
	spec, err := parseApproval(p.Spec)
	return err == nil && spec.enable != nil && spec.enable.From == f.From && spec.enable.Employer == f.Company && spec.enable.Zone == f.Zone
}

// postMatches 组织版本、岗位版本和实际额度直接关联，不能只比对岗位名称。
func (f openingFacts) postMatches(v *ent.HcmPerPostVersion, p *ent.HcmPerPolicy) bool {
	if v == nil || v.BookID != f.Book || v.OrgVersionID != f.OrgVersion || !f.approved(p) || v.PolicyID != p.ID {
		return false
	}
	if v.ValidFrom.Format(time.DateOnly) > f.From || v.ValidUntil != nil && v.ValidUntil.Format(time.DateOnly) <= f.From {
		return false
	}
	spec, err := parseApproval(p.Spec)
	post := spec.post
	return err == nil && post != nil && post.OrgVersion == f.OrgVersion && post.Position == f.Position && post.Quota == f.Quota && post.Employer == f.Company
}
