// 识别读数只在当前核验页按已授权原件、字段和读取用途批量打开。
package data

import (
	"context"
	"encoding/json"
	"go-wind-admin/app/admin/service/internal/data/ent"
	m "go-wind-admin/app/admin/service/internal/data/ent/hcmperrecognition"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
	"go-wind-admin/app/admin/service/internal/per"
)

// ReviewReadings 锁内依实际经办、原件版和核验代次重算的批次。
type ReviewReadings struct {
	Docket  *ent.HcmPerDocket  // 当前办理稿
	Jobs    []per.PhotoRequest // 逐项核准的目标
	Files   []per.Original     // 获权原件
	Binding int64              // 经办人绑定
}

// Read 提示和明文必须来自同一版原件和核验依据。
func (q ReviewReadings) Read(ctx context.Context, tx *ent.Tx, store SecretRepo) (map[per.PhotoField]per.PhotoResult, map[per.PhotoField]string, error) {
	if len(q.Jobs) == 0 {
		return nil, nil, nil
	}
	d := q.Docket
	if d.OwnerBindingID != q.Binding || d.OwnerMember != int64(store.Session.MembershipID) || d.BookID != store.Session.BookID || d.TenantID != int64(store.Session.TenantID) {
		return nil, nil, errSecret
	}
	out := map[per.PhotoField]per.PhotoResult{}
	var filters []predicate.HcmPerRecognition
	for _, j := range q.Jobs {
		out[j.Field] = per.NoReading
		filters = append(filters, readingFilter(j))
	}
	rows, err := tx.HcmPerRecognition.Query().Where(m.Or(filters...)).All(ctx)
	if err != nil || len(rows) == 0 {
		return out, nil, err
	}
	if _, err = collectReadings(rows, out); err != nil {
		return nil, nil, err
	}
	values, err := q.open(ctx, tx, store, rows)
	return out, values, err
}

// open 仅查本单独立的读数密文，已清除的引用不可解封。
func (q ReviewReadings) open(ctx context.Context, tx *ent.Tx, store SecretRepo, rows []*ent.HcmPerRecognition) (map[per.PhotoField]string, error) {
	byID := map[int64]*ent.HcmPerRecognition{}
	var ids []int64
	for _, row := range rows {
		byID[*row.ResultSecretID] = row
		ids = append(ids, *row.ResultSecretID)
	}
	d := q.Docket
	secrets, err := tx.HcmPerSecret.Query().Where(s.TenantID(d.TenantID), s.IDIn(ids...), s.CaseID(d.CaseID), s.Item("READING"), s.EraseState("OPEN"), s.EraseEpoch(0), s.PurgedAtIsNil()).ForShare().All(ctx)
	if err != nil || len(secrets) != len(rows) {
		return nil, errSecret
	}
	var links []SecretLink
	for _, r := range secrets {
		links = append(links, reference(r).Freeze())
	}
	uses, err := store.Uses.readable(ctx, tx, links)
	if err != nil {
		return nil, err
	}
	return q.decode(ctx, tx, store, readingRows{byID, secrets, uses})
}

// readingRows 整批读数及原始用途。
type readingRows struct {
	index   map[int64]*ent.HcmPerRecognition // 任务依据
	secrets []*ent.HcmPerSecret              // 本单密文
	uses    []*ent.HcmPerRetention           // 已核期限
}

// decode 一次留存本次查看全部读数的证据，失败不交付。
func (q ReviewReadings) decode(ctx context.Context, tx *ent.Tx, store SecretRepo, b readingRows) (map[per.PhotoField]string, error) {
	values := map[per.PhotoField]string{}
	ids := map[int64]string{}
	for _, row := range b.secrets {
		task := b.index[row.ID]
		use := q.share(row.ID, task.AssetID, b.uses)
		if use == nil {
			return nil, errSecret
		}
		targetGuard(tx, use)
		text, err := readingText(store, row)
		if err != nil {
			return nil, err
		}
		values[per.PhotoField(task.FieldCode)] = text
		ids[row.ID] = row.Item
	}
	log := EntryUnsealQuery{Docket: q.Docket}
	return values, log.logReview(ctx, tx, ids, reviewReader{int64(store.Session.UserID), q.Binding})
}

// share 同人其他公司或其他原件的用途不能替代本件。
func (q ReviewReadings) share(id, asset int64, uses []*ent.HcmPerRetention) *ent.HcmPerRetention {
	d := q.Docket
	var scope string
	for _, f := range q.Files {
		if f.ID == asset {
			scope = f.Scope
		}
	}
	for _, u := range uses {
		if scope != "" && u.SecretID == id && u.ScopeKey == scope && u.BookID == d.BookID && viewID(u.CaseID, d.CaseID) && u.SubjectKey != nil && *u.SubjectKey == d.SubjectKey && u.CompanyKey != nil && *u.CompanyKey == d.CompanyKey {
			return u
		}
	}
	return nil
}

// readingText 只交付识别密文中的单项文本，清除临时缓冲。
func readingText(store SecretRepo, row *ent.HcmPerSecret) (string, error) {
	raw, err := store.Keys.verify(row)
	defer clear(raw)
	var result struct {
		Value string // 原受限读数
	}
	if err != nil || json.Unmarshal(raw, &result) != nil {
		return "", errSecret
	}
	return result.Value, nil
}
