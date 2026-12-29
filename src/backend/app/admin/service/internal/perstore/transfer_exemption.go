// 劳务免占只凭原核准的名额证据和本人可核实的受控原因。
package perstore

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"slices"

	"go-wind-admin/app/admin/service/internal/data/ent"
	k "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// exemptionFact 兼容原到岗依据和后续调入的接收段依据。
type exemptionFact struct {
	Segment  string `json:"segmentNo"`  // 原段号
	Relation string `json:"relation"`   // 仅劳务
	Exempt   bool   `json:"seatExempt"` // 明确免占
	Ref      int64  `json:"exemptRef"`  // 原因受控号
}

// ExemptBasis 原任职标志必须与核准时的实际名额证据相同。
func ExemptBasis(p *ent.HcmPerSegment, rows []*ent.HcmPerBasis) bool {
	if !p.SeatExempt || p.ExemptRef == nil || *p.ExemptRef <= 0 {
		return false
	}
	found := false
	for _, r := range rows {
		if r.Kind != "QUOTA" {
			continue
		}
		if found || r.ObjectKey != p.QuotaKey || r.Evidence == "" || !matchesExemption(r, p) {
			return false
		}
		found = true
	}
	return found
}

// matchesExemption 先验证原件摘要，再取受控原单中属于该段的原因。
func matchesExemption(r *ent.HcmPerBasis, p *ent.HcmPerSegment) bool {
	var fact struct {
		exemptionFact
		Target *exemptionFact `json:"target"`
	}
	raw, err := normalizedSpec(r.Facts)
	if err != nil || digest(raw) != r.Digest || json.Unmarshal(raw, &fact) != nil {
		return false
	}
	v := fact.exemptionFact
	if fact.Target != nil {
		v = *fact.Target
	}
	return v.Segment == p.SegmentNo && v.Relation == "LABOR" && v.Exempt && v.Ref == *p.ExemptRef
}

// ExemptionReasons 同一企业同一人整批核实，冻结密文摘要，不返回原因原文。
func ExemptionReasons(ctx context.Context, tx *ent.Tx, job *ent.HcmPerEmployment, refs []int64) ([]string, error) {
	slices.Sort(refs)
	refs = slices.Compact(refs)
	rows, err := tx.HcmPerSecret.Query().Where(k.TenantID(job.TenantID), k.PersonID(job.PersonID), k.Item("EXEMPT_REASON"), k.PurgedAtIsNil(), k.IDIn(refs...)).
		Order(ent.Asc(k.FieldID)).ForShare().All(ctx)
	if err != nil {
		return nil, err
	}
	if len(rows) != len(refs) {
		return nil, roles.ErrConflict
	}
	return exemptionProofs(Vault(ctx), rows)
}

// exemptionProofs 原因缺失或不可验证均不可作为免占批准。
func exemptionProofs(v EnterpriseVault, rows []*ent.HcmPerSecret) ([]string, error) {
	if v == nil {
		return nil, ErrVaultUnavailable
	}
	var proof []string
	for _, r := range rows {
		if !validReason(v, r) {
			return nil, roles.ErrConflict
		}
		proof = append(proof, r.Digest)
	}
	return proof, nil
}

// validReason 仅校验真实性与非空性，核实后清理本次读取内容。
func validReason(v EnterpriseVault, r *ent.HcmPerSecret) bool {
	body, err := openExemption(v, r)
	defer clear(body)
	return err == nil
}

// DraftExemption 原经办重新打开原稿，仅能查看本工作本人尚未清除的原件。
func DraftExemption(ctx context.Context, tx *ent.Tx, job *ent.HcmPerEmployment, id int64) (string, error) {
	row, err := tx.HcmPerSecret.Query().Where(k.TenantID(job.TenantID), k.PersonID(job.PersonID), k.ID(id), k.Item("EXEMPT_REASON"), k.PurgedAtIsNil()).Only(ctx)
	if err != nil {
		return "", docketError(err)
	}
	body, err := openExemption(Vault(ctx), row)
	defer clear(body)
	if err != nil {
		return "", err
	}
	return string(body), nil
}

// openExemption 免占复核和草稿查阅使用相同密文完整性检查。
func openExemption(v EnterpriseVault, r *ent.HcmPerSecret) ([]byte, error) {
	if v == nil || r.Cipher == nil || digest(*r.Cipher) != r.Digest || r.KeyVersion <= 0 {
		return nil, roles.ErrConflict
	}
	key := v.Reader(r.TenantID, r.Item, r.KeyVersion)
	if key == nil {
		return nil, roles.ErrConflict
	}
	ref := per.SecretRef{Tenant: r.TenantID, UID: r.UID, Item: r.Item, Version: r.KeyVersion}
	body, err := key.Open(ref, *r.Cipher)
	if err != nil || len(bytes.TrimSpace(body)) == 0 {
		clear(body)
		return nil, roles.ErrConflict
	}
	return body, nil
}
