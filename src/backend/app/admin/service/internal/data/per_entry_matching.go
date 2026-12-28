// 候选查询只从同一原单锁内已核引用取得姓名和证件标记。
package data

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/per"
)

// EntryCandidate 已核本单经办或核查资格后，复查登记、密文和两份用途再查重。
func (r SecretRepo) EntryCandidate(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket) (CandidateQuery, error) {
	var empty CandidateQuery
	if tx == nil || r.Keys == nil || d == nil || d.TenantID != r.Keys.tenant {
		return empty, errSecret
	}
	pair, err := entryCandidatePair(d)
	if err != nil {
		return empty, err
	}
	return pair.current(ctx, tx, r)
}

// entryCandidatePair 逐项核对本单引用，批量刷新与单件原件核对使用同一约束。
func entryCandidatePair(d *ent.HcmPerDocket) (entryPair, error) {
	var empty entryPair
	form, err := decodeForm(d)
	if err != nil || form.Content.Revision != d.RevisionID {
		return empty, errSecret
	}
	// 逐项确认识别依据与填写值指向同一份密文。
	c := form.Content
	name, id := c.Comparisons[per.IDName], c.Comparisons[per.IDNumber]
	if name.Value.Item != "NAME" || id.Value.Item != "ID" || name.Value.ID != c.Fields["name"].Ref || id.Value.ID != c.Fields["identity.number"].Ref {
		return empty, errSecret
	}
	pair := entryPair{name, id, d, c.Originals.Document}
	return pair, nil
}

// current 核对真正持有的密文和使用份额，不能越过撤用或换版。
func (pair entryPair) current(ctx context.Context, tx *ent.Tx, r SecretRepo) (CandidateQuery, error) {
	var empty CandidateQuery
	name, id, d := pair.name, pair.id, pair.row
	// 只锁当前两份密文，候选组使用标记，不把号码交给后续业务。
	rows, err := tx.HcmPerSecret.Query().Where(s.TenantID(d.TenantID), s.IDIn(name.Value.ID, id.Value.ID), entrySecrets(d), s.EraseState("OPEN"),
		s.PurgedAtIsNil(), s.EraseEpoch(0), s.CipherNotNil()).Order(s.ByID()).ForUpdate().All(ctx)
	if err != nil || len(rows) != 2 {
		return empty, errSecret
	}
	if err := pair.checkUses(ctx, tx, r); err != nil {
		return empty, err
	}
	return pair.query(r, rows)
}

// entryPair 资料版本和用途来自核准表单。
type entryPair struct {
	name, id Comparison        // 姓名和证件匹配标记
	row      *ent.HcmPerDocket // 本次原单修订
	kind     string            // 证件种类
}

// checkUses 注销、到期或一项被替换，整组都不可再用。
func (p entryPair) checkUses(ctx context.Context, tx *ent.Tx, r SecretRepo) error {
	uses, err := r.Uses.readable(ctx, tx, []SecretLink{p.name.Value, p.id.Value})
	if err != nil {
		return err
	}
	return p.verifyUses(tx, uses)
}

// verifyUses 在已装入的用途批次中复核每项引用，直到提交前仍受原用途保护。
func (p entryPair) verifyUses(tx *ent.Tx, uses []*ent.HcmPerRetention) error {
	d := p.row
	for _, c := range []Comparison{p.name, p.id} {
		q := SecretRead{Ref: SecretRef{ID: c.Value.ID, Tenant: d.TenantID}, Scope: c.Scope, Book: d.BookID}
		u := comparisonShare(q, uses)
		if u == nil || !usable(u) || !viewID(u.CaseID, d.CaseID) || u.SubjectKey == nil || *u.SubjectKey != d.SubjectKey || u.CompanyKey == nil || *u.CompanyKey != d.CompanyKey {
			return errSecret
		}
		targetGuard(tx, u)
	}
	return nil
}

// query 核对证件号与原独立匹配标记，号码用完立即清空。
func (p entryPair) query(r SecretRepo, rows []*ent.HcmPerSecret) (CandidateQuery, error) {
	var empty CandidateQuery
	name, id := rows[0], rows[1]
	if id.Item == "NAME" {
		name, id = id, name
	}
	if reference(name).Freeze() != p.name.Value || reference(id).Freeze() != p.id.Value || id.Marker == nil {
		return empty, errSecret
	}
	kind, marker, err := p.marker(r, id)
	if err != nil {
		return empty, err
	}
	// 通过核查后才短暂打开核准姓名。
	text, err := r.Keys.verify(name)
	defer clear(text)
	if err != nil || len(text) == 0 {
		return empty, errSecret
	}
	return CandidateQuery{Tenant: p.row.TenantID, Document: kind, Marker: marker.current, legacy: marker.previous, Name: string(text)}, nil
}

// marker 同时核对证件种类、密文与匹配用途。
func (p entryPair) marker(r SecretRepo, id *ent.HcmPerSecret) (string, documentTags, error) {
	kind := p.kind
	if kind == "ID" {
		kind = "CN_ID"
	}
	raw, err := r.Keys.verify(id)
	defer clear(raw)
	if err != nil {
		return "", documentTags{}, err
	}
	marker, err := r.Keys.documentTags(kind, raw)
	if err != nil || *id.Marker != marker.original(raw) {
		return "", documentTags{}, errSecret
	}
	return kind, marker, nil
}
