// 接手仅接续代录责任。签字人、原件和本人曾提出的异议均由原证据保留。
package perstore

import (
	"context"
	"encoding/json"
	"fmt"
	"go-wind-admin/app/admin/service/internal/per"

	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	h "go-wind-admin/app/admin/service/internal/data/ent/hcmperinvolvement"
	"go-wind-admin/app/admin/service/internal/flow"
)

// proxyWriter 当前可编辑稿只认本代经办。待到岗的填写引用须指向真实原代录人。
func proxyWriter(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket) (bool, error) {
	if d != nil && d.FillMode == "SELF" {
		return ReopenedEntry(ctx, tx, d)
	}
	if proxyDocket(d) {
		return true, nil
	}
	if d != nil && d.WriterRef == nil {
		return signedProxy(ctx, tx, d)
	}
	if d == nil || d.Stage != "ARRIVAL" || d.Kind != "ENTRY" || d.FillMode != "PROXY" || d.WriterRef == nil || d.OwnerEpoch <= 1 || d.OwnerBindingID <= 0 || len(d.Form) == 0 {
		return false, nil
	}
	// 不能只按旧引用文本推断接手关系。当前有效的接手和原本的填写人两边都要核对。
	valid, err := proxyPeople(tx, d).Where(h.RoleCode("TAKEOVER"), h.OwnerEpoch(d.OwnerEpoch), h.RoleMemberID(d.OwnerMember), h.RoleBindingID(d.OwnerBindingID)).Exist(ctx)
	if err != nil || !valid {
		return false, err
	}
	return originalProxy(ctx, tx, d)
}

// proxyPeople 取同企业、账套、同一原单修订的参与记录。
func proxyPeople(tx *ent.Tx, d *ent.HcmPerDocket) *ent.HcmPerInvolvementQuery {
	return tx.HcmPerInvolvement.Query().Where(h.TenantID(d.TenantID), h.BookID(d.BookID), h.RootCaseID(d.RootCaseID), h.CaseID(d.CaseID), h.RevisionID(d.RevisionID))
}

// originalProxy 核实旧填写人只为查验原单，不向旧代录人恢复办理权限。
func originalProxy(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket) (bool, error) {
	former, err := proxyPeople(tx, d).Where(h.RoleCode("PROXY"), h.OwnerEpochLT(d.OwnerEpoch)).Order(ent.Desc(h.FieldOwnerEpoch)).First(ctx)
	if ent.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	id := fmt.Sprint(former.RoleBindingID)
	return *d.WriterRef == id || *d.WriterRef == "binding:"+id, nil
}

// renew 原签名只作更正前件。补交、重送各升一代，原确认不能传入新版。
func (v *proxyBasis) renew(d *ent.HcmPerDocket) bool {
	var form struct {
		Renewal *per.ProxyRenewal `json:"renewal"`
	}
	if json.Unmarshal(d.Form, &form) != nil || form.Renewal == nil {
		return false
	}
	p, r := &v.Record, form.Renewal
	if r.Revision != d.RevisionID || r.Owner != d.OwnerEpoch || !p.Current(r.Owner, r.Fill, p.Edition) {
		return false
	}
	// 避免普通切换填写方式或过期表单取得补交资格。
	if !renewalStage(d, r) {
		return false
	}
	if p.Ready() {
		p.Response = "UNCONFIRMED"
	}
	p.FillEpoch = d.FillEpoch
	return true
}

// renewalStage 只承认退补和紧接其后的重送，越代或未升代均无效。
func renewalStage(d *ent.HcmPerDocket, r *per.ProxyRenewal) bool {
	return d.Stage == "SUPPLEMENT" && d.FillEpoch == r.Fill+1 || d.Stage == "VERIFY" && d.FillEpoch == r.Fill+2
}

// continued 同一经办按原单重核起点换代，跨经办必须核完接手轨迹。
func (v proxyBasis) continued(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket) (proxyBasis, error) {
	p := v.Record
	if p.Current(d.OwnerEpoch, d.FillEpoch, p.Edition) || v.renew(d) {
		return v, nil
	}
	delta := d.OwnerEpoch - p.OwnerEpoch
	if delta <= 0 || d.FillEpoch-p.FillEpoch != delta || !p.Current(p.OwnerEpoch, p.FillEpoch, p.Edition) {
		return proxyBasis{}, flow.ErrConflict
	}
	// 一次读取所有接手换代，不在逐代核查中再查库。
	rows, err := proxyPeople(tx, d).Where(h.RoleCode("TAKEOVER"), h.OwnerEpochGT(p.OwnerEpoch), h.OwnerEpochLTE(d.OwnerEpoch)).
		Order(ent.Asc(h.FieldOwnerEpoch)).All(ctx)
	if err != nil {
		return proxyBasis{}, err
	}
	if int64(len(rows)) != delta {
		return proxyBasis{}, flow.ErrConflict
	}
	return v.transfer(d, rows)
}

// transfer 现经办须与最终指派完全一致。旧异议和纠正状态不因接手解除。
func (v proxyBasis) transfer(d *ent.HcmPerDocket, rows []*ent.HcmPerInvolvement) (proxyBasis, error) {
	if !v.advance(rows) {
		return proxyBasis{}, flow.ErrConflict
	}
	p := &v.Record
	last := rows[len(rows)-1]
	if last.RoleBindingID != d.OwnerBindingID || last.RoleMemberID != d.OwnerMember {
		return proxyBasis{}, flow.ErrConflict
	}
	// 待到岗不改原填写人。可编辑稿的新操作由刚接手的经办独立签字。
	if d.Stage != "ARRIVAL" {
		p.Clerk = last.RolePersonKey
	}
	if p.Ready() {
		p.Response = "UNCONFIRMED"
	}
	if !p.Current(d.OwnerEpoch, d.FillEpoch, p.Edition) {
		return proxyBasis{}, flow.ErrConflict
	}
	return v, nil
}

// advance 不允许跳过某代的指派或以旧的填写代次重放原证据。
func (v *proxyBasis) advance(rows []*ent.HcmPerInvolvement) bool {
	p := &v.Record
	for _, r := range rows {
		if r.OwnerEpoch != p.OwnerEpoch+1 || r.ReasonRef == nil || *r.ReasonRef <= 0 || r.RolePersonKey == p.Subject {
			return false
		}
		p.OwnerEpoch++
		p.FillEpoch++
	}
	return len(rows) > 0
}

// signedProxy 送核后填写权已收回。只能凭本单本修订的正式提交与实际接手记录核实签署人。
func signedProxy(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket) (bool, error) {
	if d.Kind != "ENTRY" || d.FillMode != "PROXY" || d.OwnerBindingID <= 0 || len(d.Form) == 0 || d.Stage == "FILL" || d.Stage == "SUPPLEMENT" {
		return false, nil
	}
	row, err := tx.HcmPerEvidence.Query().Where(e.TenantID(d.TenantID), e.BookID(d.BookID), e.RevisionID(d.RevisionID),
		e.EventKey("PROXY_SUBMIT")).Order(ent.Desc(e.FieldEdition)).First(ctx)
	if ent.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	// 仅当前经办人与原签署身份一致时可直接采用。
	if row.MemberID == d.OwnerMember && row.BindingID == d.OwnerBindingID {
		return true, nil
	}
	return signedBeforeTransfer(ctx, tx, d, row)
}

// signedBeforeTransfer 跨代保留原签名须同时有原代录参与、当前接手。完整代次链另由 continued 复核。
func signedBeforeTransfer(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket, row *ent.HcmPerEvidence) (bool, error) {
	if d.OwnerEpoch <= 1 {
		return false, nil
	}
	valid, err := proxyPeople(tx, d).Where(h.RoleCode("TAKEOVER"), h.OwnerEpoch(d.OwnerEpoch), h.RoleMemberID(d.OwnerMember), h.RoleBindingID(d.OwnerBindingID)).Exist(ctx)
	if err != nil || !valid {
		return false, err
	}
	return proxyPeople(tx, d).Where(h.RoleCode("PROXY"), h.OwnerEpochLT(d.OwnerEpoch), h.RoleMemberID(row.MemberID),
		h.RoleBindingID(row.BindingID), h.CommandID(row.CommandID)).Exist(ctx)
}
