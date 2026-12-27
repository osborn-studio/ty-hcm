// 手工发单的在办判断必须使用用工安排的实际到岗日。
package data

import (
	"context"
	"encoding/json"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// prepareDay 先核定业务日，锁定原稿后才可补写，后续登记沿用锁内版本。
func (v ManualOffer) prepareDay(ctx context.Context, tx *ent.Tx, q *perstore.DocketIssue) (time.Time, error) {
	day, err := time.Parse(time.DateOnly, v.Terms.Arrangement.Start)
	if err != nil || tx == nil || q.Command == nil {
		return day, roles.ErrInvalid
	}
	row, err := tx.HcmRevision.Query().Where(r.TenantID(v.Position.Tenant), r.BookID(v.Position.Book),
		r.ID(q.RevisionID), r.Version(q.ExpectedVersion)).Only(ctx)
	if ent.IsNotFound(err) {
		return day, flow.ErrConflict
	}
	if err != nil {
		return day, err
	}
	// 先原单再修订，检查页面版本仍指向同一份稿件。
	ok, err := LockPERDraft(ctx, tx, row)
	if err != nil {
		return day, err
	}
	if !ok || row.BusinessDate != nil && row.BusinessDate.Format(time.DateOnly) != v.Terms.Arrangement.Start {
		return day, flow.ErrConflict
	}
	return day, v.fillDay(ctx, tx, q, row)
}

// fillDay 沿用草稿暂存的状态和版本约束，再交发单入口复核登记及经办。
func (v ManualOffer) fillDay(ctx context.Context, tx *ent.Tx, q *perstore.DocketIssue, row *ent.HcmRevision) error {
	raw, owner, err := v.datedPayload(row)
	if err != nil || raw == nil {
		return err
	}
	edit := perstore.DraftEdit{Actor: q.Owner, OwnerKey: owner, Action: "SAVE", Number: row.RevisionNo, Version: q.ExpectedVersion, Payload: raw, Now: q.Command.CreatedAt}
	saved, err := edit.Save(ctx, tx.Client(), row)
	if err == nil {
		q.ExpectedVersion = saved.Version
	}
	return err
}

// datedPayload 已有日期只能一致，空稿仅补日期，不覆盖其余已填字段。
func (v ManualOffer) datedPayload(row *ent.HcmRevision) ([]byte, string, error) {
	var form, fields map[string]json.RawMessage
	var owner, old string
	if json.Unmarshal(row.Payload, &form) != nil || json.Unmarshal(form["Owner"], &owner) != nil ||
		json.Unmarshal(form["Data"], &fields) != nil || fields == nil {
		return nil, "", flow.ErrConflict
	}
	if raw := fields["arrival_date"]; raw != nil && json.Unmarshal(raw, &old) != nil || old != "" && old != v.Terms.Arrangement.Start {
		return nil, "", flow.ErrConflict
	}
	// 一致时不额外推进草稿版本。
	if old == v.Terms.Arrangement.Start {
		return nil, owner, nil
	}
	data, err := mergeCapture(fields, map[string]any{"arrival_date": v.Terms.Arrangement.Start})
	if err != nil {
		return nil, "", err
	}
	form["Data"] = data
	raw, err := json.Marshal(form)
	return raw, owner, err
}
