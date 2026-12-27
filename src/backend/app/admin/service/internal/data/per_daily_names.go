// 待入职名册仅在当次授权后核对原单上的姓名引用及其独立保留用途。
package data

import (
	"context"
	"encoding/json"
	"go-wind-admin/app/admin/service/internal/data/ent"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/roles"
)

// DailyNames 同一企业按申请修订批量回读，不能用人员现值替代申请值。
func (r SecretRepo) DailyNames(ctx context.Context, tx *ent.Tx, docs []*ent.HcmPerDocket) (map[int64]string, error) {
	if len(docs) == 0 {
		return nil, roles.ErrInvalid
	}
	byID, ids, err := nameReferences(docs)
	if err != nil {
		return nil, err
	}
	// 只批量读取同一企业尚未销毁的姓名密文。
	rows, err := tx.HcmPerSecret.Query().Where(s.TenantID(docs[0].TenantID), s.IDIn(ids...), s.Item("NAME"), s.PurgedAtIsNil(), s.EraseState("OPEN"), s.EraseEpoch(0), s.CipherNotNil(), s.ObjectKeyIsNil()).ForShare().All(ctx)
	if err != nil || len(rows) != len(docs) {
		return nil, roles.ErrConflict
	}
	return r.readNames(ctx, tx, dailyNames{rows, byID})
}

// dailyNames 一次查询的资料和原单索引。
type dailyNames struct {
	rows []*ent.HcmPerSecret         // 原申请姓名
	docs map[int64]*ent.HcmPerDocket // 同企业原单
}

// readNames 批量判断到期与删除，再检查每项独立用途。
func (r SecretRepo) readNames(ctx context.Context, tx *ent.Tx, b dailyNames) (map[int64]string, error) {
	var refs []SecretLink
	for _, row := range b.rows {
		refs = append(refs, reference(row).Freeze())
	}
	uses, err := r.Uses.readable(ctx, tx, refs)
	if err != nil {
		return nil, err
	}
	return r.decodeNames(tx, b, uses)
}

// decodeNames 解封后只保留必要姓名。
func (r SecretRepo) decodeNames(tx *ent.Tx, b dailyNames, uses []*ent.HcmPerRetention) (map[int64]string, error) {
	names := map[int64]string{}
	// 复用填写和核验时的原单用途限定。
	for _, row := range b.rows {
		d := b.docs[row.ID]
		q := SecretRead{Ref: reference(row), Book: d.BookID, Scope: entryUse(d, 0, "name").Scope}
		u := comparisonShare(q, uses)
		if !nameUse(d, row, u) {
			return nil, roles.ErrConflict
		}
		targetGuard(tx, u)
		// 明文只留在当前已核资料列中。
		raw, err := r.Keys.verify(row)
		if err != nil {
			return nil, roles.ErrConflict
		}
		names[d.RevisionID] = string(raw)
		clear(raw)
	}
	return names, nil
}

// nameUse 同单、同人、同公司均为必要条件。
func nameUse(d *ent.HcmPerDocket, row *ent.HcmPerSecret, u *ent.HcmPerRetention) bool {
	return viewID(row.CaseID, d.CaseID) && u != nil && usable(u) && viewID(u.CaseID, d.CaseID) && u.SubjectKey != nil && *u.SubjectKey == d.SubjectKey && u.CompanyKey != nil && *u.CompanyKey == d.CompanyKey
}

// nameReferences 不允许另一份单据复用本次的未建档姓名。
func nameReferences(docs []*ent.HcmPerDocket) (map[int64]*ent.HcmPerDocket, []int64, error) {
	byID := map[int64]*ent.HcmPerDocket{}
	var ids []int64
	for _, d := range docs {
		var f FormContent
		if d.TenantID != docs[0].TenantID || d.BookID != docs[0].BookID || d.Kind != "ENTRY" || json.Unmarshal(d.Form, &f) != nil {
			return nil, nil, roles.ErrConflict
		}
		// 原单必须持有独立的姓名密文。
		id := f.Fields["name"].Ref
		if id <= 0 || byID[id] != nil {
			return nil, nil, roles.ErrConflict
		}
		byID[id] = d
		ids = append(ids, id)
	}
	return byID, ids, nil
}
