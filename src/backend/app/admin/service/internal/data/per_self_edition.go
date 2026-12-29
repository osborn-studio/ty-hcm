// 本人上传只按原单、修订、槽位和历史原件计版，切换单双面也不能重用版号。
package data

import (
	"context"
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperasset"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
	"go-wind-admin/app/admin/service/internal/roles"
)

// NextEntryEdition 归单历史含撤用版本，当前表单还可能含代录或重开的合法版本。
func (e SelfEntry) NextEntryEdition(ctx context.Context, db *ent.Client, p UploadPlan) (int64, error) {
	d := e.Row
	scope := entryUse(d, 0, fmt.Sprintf("%s/%s/%d", photoKey(p), p.Category, p.Sequence))
	var ids []int64
	err := db.HcmPerRetention.Query().Where(u.TenantID(d.TenantID), u.BookID(d.BookID), u.CaseID(d.CaseID),
		u.SubjectKey(d.SubjectKey), u.CompanyKey(d.CompanyKey), u.ScopeKey(scope.Scope)).Select(u.FieldSecretID).Scan(ctx, &ids)
	if err != nil {
		return 0, err
	}
	next := e.NextEdition(p.Category, p.Sequence)
	if len(ids) == 0 {
		return next, nil
	}
	// 只读取最高版号，撤用、密文清除都不会降低版次。
	row, err := db.HcmPerAsset.Query().Where(a.TenantID(d.TenantID), a.SecretIDIn(ids...), a.Category(p.Category), a.Seq(p.Sequence)).
		Select(a.FieldEdition).Order(ent.Desc(a.FieldEdition)).First(ctx)
	if err != nil {
		return 0, err
	}
	return max(next, row.Edition+1), nil
}

// verifyEdition 已锁原单后重算首传、续传和归单的业务槽位。
func (f materialForm) verifyEdition(ctx context.Context, tx *ent.Tx, p UploadPlan) error {
	next, err := (SelfEntry{Form: f.EntryForm, Row: f.row}).NextEntryEdition(ctx, tx.Client(), p)
	if err != nil {
		return err
	}
	if p.Edition != next {
		return roles.ErrConflict
	}
	// 已核历史版次，另用当前在用版复核类别与页序。
	p.Edition = f.Content.previous(p).Edition + 1
	if !f.Content.nextAsset(p) {
		return roles.ErrConflict
	}
	return nil
}

// withdrawPhotos 同槽替换或形态切换时一次撤用全部退出的原件，另一面未换则保留。
func (c FormContent) withdrawPhotos(ctx context.Context, tx *ent.Tx, p UploadPlan) error {
	cond := c.photoSlots(p)
	if len(cond) == 0 {
		return nil
	}
	n, err := tx.HcmPerAsset.Update().Where(a.TenantID(p.Tenant), a.SupersededAtIsNil(), a.Or(cond...)).SetSupersededAt(time.Now().UTC()).AddVersion(1).Save(ctx)
	if err == nil && n != len(cond) {
		return roles.ErrConflict
	}
	return err
}

// photoSlots 选交件只替换自己的当前槽位。
func (c FormContent) photoSlots(p UploadPlan) []predicate.HcmPerAsset {
	var cond []predicate.HcmPerAsset
	for i, file := range c.Originals.Files {
		if !withdrawSlot(p, file.Category, int32(i+1)) {
			continue
		}
		cond = append(cond, a.And(a.ID(file.ID), a.SecretID(file.Secret), a.Category(file.Category), a.Edition(file.Edition)))
	}
	// 登记表和其他材料不参与证件换面。
	if materialUpload(p.Category) && c.previous(p).ID > 0 {
		prev := c.previous(p)
		cond = append(cond, a.And(a.ID(prev.ID), a.SecretID(prev.Secret), a.Category(p.Category), a.Edition(prev.Edition)))
	}
	if p.Category == "BANK_CARD" && c.Card.ID > 0 {
		cond = append(cond, a.And(a.ID(c.Card.ID), a.SecretID(c.Card.Secret), a.Category(p.Category), a.Edition(c.Card.Edition)))
	}
	return cond
}

// withdrawSlot 双面合件不能与正反面并存，其他证件只替换指定页。
func withdrawSlot(p UploadPlan, category string, sequence int32) bool {
	switch p.Category {
	case "BANK_CARD", "OTHER", "ENTRY_FORM":
		return false
	case "ID_INFO":
		return category == p.Category && p.Sequence == sequence
	default:
		return category == p.Category || category == "ID_BOTH" || p.Category == "ID_BOTH"
	}
}
