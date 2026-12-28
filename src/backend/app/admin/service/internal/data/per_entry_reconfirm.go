// 入职审批前，共用资料换版须重新核对，当前版本与本单补件一起提交。
package data

import (
	"context"
	"encoding/json"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// recheckShared 已送审单由退回和执行处置，禁止直接换版。允许补交的原单只更新确有变化的资料。
func (k reviewDocket) recheckShared(ctx context.Context, tx *ent.Tx, f *EntryForm, now ProfileWorkQuery) error {
	switch f.Stage {
	case "FILL", "VERIFY", "RETURNED", "SUPPLEMENT":
	default:
		return nil
	}
	// 本人打开表单和正式送审使用同一版本口径。
	rows, err := now.currentProfiles(ctx, tx)
	if err != nil {
		return err
	}
	changed, err := f.currentValues(rows)
	if err != nil || len(changed) == 0 && !f.resumingShared() {
		return err
	}
	return k.acceptShared(ctx, tx, rows, sharedIssue{doc: k.row, form: f, at: now.At, changed: changed})
}

// acceptShared 本人再次打开表单前同时撤回旧的核验和确认。
func (k reviewDocket) acceptShared(ctx context.Context, tx *ent.Tx, rows []*ent.HcmPerProfile, grant sharedIssue) error {
	f := grant.form
	if err := k.refreshAccess(ctx, tx, false); err != nil {
		return err
	}
	// 共用资料限于本人有在职用途的版本，按新原单独立登记。
	if err := grant.adoptCurrent(ctx, tx, rows); err != nil {
		return err
	}
	// 首次采用现值即把引用和本修订用途一起固化，不依赖后续上传。
	f.Content.Revision = f.Target.Revision
	// 保留已有应补项和未涉及的核验，旧确认不再适用于新现值。
	f.Content.Truth = 0
	if f.Stage != "FILL" {
		f.Stage = "SUPPLEMENT"
	}
	return k.refreshShared(ctx, tx, f, EntryReviewCommand{Target: f.Target, OwnerEpoch: k.row.OwnerEpoch, At: grant.at, Values: grant.changed})
}

// currentValues 同一整卡的开户行和卡号同时指向现卡，不能保留旧填报值。
func (f *EntryForm) currentValues(rows []*ent.HcmPerProfile) (map[string]int64, error) {
	changed := make(map[string]int64)
	for _, row := range rows {
		for _, key := range sharedKeys(row.FieldCode) {
			if row.SecretID == nil || *row.SecretID <= 0 || row.Edition <= 0 || changed[key] != 0 {
				return nil, roles.ErrConflict
			}
			v := FormValue{Ref: *row.SecretID, Edition: row.Edition, Source: "SHARED"}
			if f.Content.Fields[key] == v {
				continue
			}
			// 系统重认使用固定说明，不借用申请人或审批人的受控事由。
			if f.Content.Returns == nil {
				f.Content.Returns = map[string]FormReturn{}
			}
			f.Content.Fields[key] = v
			f.Content.Returns[key] = FormReturn{ReadOnly: true, Edition: row.Edition}
			changed[key] = v.Ref
		}
	}
	return changed, nil
}

// sharedKeys 共用资料换版只收回有关字段，不调整本单可用照片。
func sharedKeys(field string) []string {
	switch field {
	case "NAME":
		return []string{"name"}
	case "PHONE":
		return []string{"phone"}
	case "ID":
		return []string{"identity.kind", "identity.number"}
	case "CARD":
		return []string{"bank.name", "bank.number"}
	default:
		return nil
	}
}

// SharedConfirmation 只认锁内写入的共用值版本。经办手工退回仍必须关联逐项原因。
func (c FormContent) SharedConfirmation(key string) bool {
	v, r := c.Fields[key], c.Returns[key]
	return r.ReadOnly && r.Reason == 0 && sharedField(key) && v.Source == "SHARED" && v.Ref > 0 && v.Edition > 0 && v.Edition == r.Edition
}

// refreshShared 在当前原单内升版，按实际变化收回旧查重、核验及填写资格，再把新版本交给本人。
func (k reviewDocket) refreshShared(ctx context.Context, tx *ent.Tx, f *EntryForm, q EntryReviewCommand) error {
	d := k.row
	k.keepProxyRenewal(f)
	raw, err := json.Marshal([]any{d.BasisDigest, f.Content.Fields})
	if err != nil {
		return err
	}
	q.Digest = sumText(raw)
	scope := entryReviewScope{tenant: d.TenantID, book: d.BookID, revision: d.RevisionID}
	if err = scope.invalidateItems(ctx, tx, q.Values, &f.Content); err != nil {
		return err
	}
	// 更新、重读同一持锁版本，不把旧页面据此升级为新版本的写请求。
	if err = q.persist(ctx, tx, k, *f); err != nil {
		return err
	}
	return k.reloadShared(ctx, tx, f)
}

// reloadShared 保留调用方持有的原单指针，改用同事务刚落库的版本定位。
func (k reviewDocket) reloadShared(ctx context.Context, tx *ent.Tx, f *EntryForm) error {
	row, err := tx.HcmPerDocket.Get(ctx, k.row.ID)
	if err != nil {
		return err
	}
	*k.row = *row
	f.Target = formTarget(row)
	return nil
}

// keepProxyRenewal 保留需要重新核对共用资料的原始代录代次。
func (k reviewDocket) keepProxyRenewal(f *EntryForm) {
	d := k.row
	// 只在本修订从已交核转补交时记录换代，连续换版不抬高原始起点。
	if f.Mode == "PROXY" && f.Stage == "SUPPLEMENT" && (d.Stage == "VERIFY" || d.Stage == "RETURNED") {
		f.Content.Renewal = &per.ProxyRenewal{Revision: d.RevisionID, Owner: d.OwnerEpoch, Fill: d.FillEpoch}
	}
}
