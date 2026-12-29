// 名单启用保留来源行及独立核准关系。没有到岗行为，不能套用入职的打卡正文。
package perstore

import (
	"encoding/json"
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// OpeningPay 取自名单采用事务中重查的同一原行、双人核对和岗位政策。
type OpeningPay struct {
	Rows         OnboardRows            // 已写入的工作和主岗
	Job, Segment int64                  // 刚建成的雇佣及主职行号
	Line         *ent.HcmPerImportLine  // 本账套原件
	Check        int64                  // 独立核准命令
	GroupDigest  string                 // 整组来源摘要
	Post         *ent.HcmPerPostVersion // 实际核准岗位
	Enable       *ent.HcmPerPolicy      // 启用日依据
	Duty         *DutyFacts             // 工资组合和责任
}

// openingOrigin 对每个对象重复绑定原单、工作、来源行及核对凭据，跨单拼接时必须拒绝。
type openingOrigin struct {
	SeatExempt     bool   `json:"seatExempt,omitempty"` // 异动、支援与离职共用的明确免占选择
	Exempt         int64  `json:"exemptRef,omitempty"`  // 本人免占原因引用，旧占编凭据不增加键
	Tenant         int64  `json:"tenantId"`             // 企业
	Book           int64  `json:"bookId"`               // 原账套
	Job            int64  `json:"employmentId"`         // 工作
	Employment     string `json:"employmentNo"`         // 工作号
	Segment        int64  `json:"segmentId"`            // 主岗
	Number         string `json:"segmentNo"`            // 段号
	Revision       int64  `json:"revisionId"`           // 核准修订
	Group          int64  `json:"groupId"`              // 原组
	GroupDigest    string `json:"groupDigest"`          // 整组摘要
	Line           int64  `json:"lineId"`               // 原行
	Review         int64  `json:"reviewId"`             // 核对记录
	Check          int64  `json:"checkCommandId"`       // 独立核准命令
	Proof          string `json:"evidence"`             // 双人凭据摘要
	From           string `json:"validFrom"`            // 启用首日
	Until          string `json:"validUntil"`           // 采用时的开放上界
	Enable         int64  `json:"enableId"`             // 启用政策
	EnabledVersion int64  `json:"enableVersion"`        // 启用政策修订
	Post           int64  `json:"postId"`               // 岗位版本行
	OrgVersion     int64  `json:"orgVersionId"`         // 组织版本
}

// openingDuties 只投影任职、六项责任与全额成本，禁止写入原件内容和金额。
type openingDuties struct {
	Org       int64  `json:"orgId"`     // 实际组织
	Company   string `json:"company"`   // 实际雇主
	Relation  string `json:"relation"`  // 用工关系
	Position  string `json:"position"`  // 岗位
	Quota     string `json:"quota"`     // 额度
	Zone      string `json:"zone"`      // 属地
	GroupKey  string `json:"payGroup"`  // 工资组
	Payor     string `json:"payor"`     // 支付方
	Currency  string `json:"currency"`  // 币种
	Worksite  string `json:"worksite"`  // 工作地
	Operator  string `json:"operator"`  // 经营方
	Legal     string `json:"legal"`     // 法定责任方
	Declarant string `json:"declarant"` // 申报方
	Calendar  string `json:"calendar"`  // 日历
	Center    string `json:"center"`    // 成本中心
	Ratio     string `json:"ratio"`     // 比例
}

// openingFacts 每行按自身类别引用相应核准政策，不把职责政策号用作岗位号。
type openingFacts struct {
	openingOrigin
	openingDuties
	Schema       string `json:"schema"`         // 与表标识同时验证
	Version      int    `json:"version"`        // 正文版
	Kind         string `json:"kind"`           // 对象类别
	Object       string `json:"objectKey"`      // 对象键
	Policy       int64  `json:"policyId"`       // 政策原号
	Key          string `json:"policyKey"`      // 政策键
	Edition      int64  `json:"policyRevision"` // 对象核准版
	PolicyDigest string `json:"policyDigest"`   // 规范化原文摘要
	Approval     string `json:"approvalRef"`    // 核准凭据
}

// origin 取已验证的原行和本次实际写入的主键，工作号不替代段号。
func (x OpeningPay) origin() openingOrigin {
	r, l := x.Rows, x.Line
	return openingOrigin{Tenant: r.Tenant, Book: r.Book, Job: x.Job, Employment: r.EmploymentNo, Segment: x.Segment, Number: r.Segment,
		Revision: r.Revision, Group: l.GroupID, GroupDigest: x.GroupDigest, Line: l.ID, Review: *l.ReviewID, Check: x.Check, Proof: r.Proof,
		From: r.Day.Format(time.DateOnly), Enable: x.Enable.ID, EnabledVersion: x.Enable.RevisionNo, Post: x.Post.ID, OrgVersion: x.Post.OrgVersionID}
}

// openingTerms 写入和回读都从已核准的任职及工资政策提取相同责任。
func openingTerms(r OnboardRows, d EntryProof) openingDuties {
	return openingDuties{Org: r.OrgID, Company: r.Company, Relation: r.Relation, Position: r.Position, Quota: r.Quota, Zone: r.Zone,
		GroupKey: d.PayGroup, Payor: d.Payor, Currency: d.Currency, Worksite: d.Worksite, Operator: d.Operator, Legal: d.Legal, Declarant: d.Declarant, Calendar: d.Calendar, Center: d.Center, Ratio: d.Ratio}
}

// Stamp 批准件和行摘要分别保留，按全量字段规范化后封存。
func (x OpeningPay) Stamp(row *ent.HcmPerBasisCreate, p *ent.HcmPerPolicy, kind, key string) error {
	if x.Line == nil || x.Line.ReviewID == nil || x.Duty == nil || x.Enable == nil || x.Post == nil || p == nil {
		return errPayrollInvalid
	}
	f := openingFacts{openingOrigin: x.origin(), openingDuties: openingTerms(x.Rows, x.Duty.EntryProof), Schema: "OPENING", Version: 1, Kind: kind, Object: key,
		Policy: p.ID, Key: p.PolicyKey, Edition: p.RevisionNo, PolicyDigest: p.Digest, Approval: p.ApprovalRef}
	// 免占与占用共用同一岗位政策，只附加核准的原因编号。
	if x.Rows.ExemptRef != nil {
		f.SeatExempt, f.Exempt = true, *x.Rows.ExemptRef
	}
	raw, err := json.Marshal(f)
	if err != nil {
		return err
	}
	body, err := normalizedSpec(raw)
	if err != nil {
		return err
	}
	// 启用原单所有依据与工作在同一事务生成。
	row.SetTenantID(f.Tenant).SetOriginBookID(f.Book).SetRevisionID(f.Revision).SetSegmentID(f.Segment).SetValidFrom(x.Rows.Day).
		SetKind(kind).SetObjectKey(key).SetSourceKey(f.Key).SetSourceVersion(f.Edition).SetEvidence(f.Proof).SetProofSchema(f.Schema).SetFacts(body).SetDigest(digest(body))
	return nil
}

// assignment 只复用职责和成本的内存核对，绝不补入到岗或打卡数据。
func (f openingFacts) assignment() EntryProof {
	return EntryProof{Segment: f.Number, Org: fmt.Sprint(f.Org), Company: f.Company, Relation: f.Relation, Position: f.Position, Quota: f.Quota, Zone: f.Zone,
		PayGroup: f.GroupKey, Payor: f.Payor, Currency: f.Currency, Worksite: f.Worksite, Operator: f.Operator, Legal: f.Legal, Declarant: f.Declarant, Calendar: f.Calendar, Center: f.Center, Ratio: f.Ratio}
}
