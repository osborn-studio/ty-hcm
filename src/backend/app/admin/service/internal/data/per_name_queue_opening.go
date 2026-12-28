// 启用名单待办按修订批量装入第一行、原表与保留用途。只有登记的来源能解析原表。
package data

import (
	"context"
	"encoding/json"
	"fmt"

	"go-wind-admin/app/admin/service/internal/data/ent"
	line "go-wind-admin/app/admin/service/internal/data/ent/hcmperimportline"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
)

// OpeningQueueQuery 在原表引用和用途核准后，由名单来源按与详情相同的模板生成查重条件。
type OpeningQueueQuery func(SecretRepo, *ent.HcmPerDocket, []byte) (CandidateQuery, error)

// queueOpening 一份已核对原单命令和实名归属的名单引用。
type queueOpening struct {
	doc *ent.HcmPerDocket // 当前修订唯一来源
	ref SecretRef         // 密封原表
	use SecretUse         // 原提交用途
}

// openings 批量读取这些名单的原行，只接受每份原表的第一行。
func (b *NameQueueFacts) openings(ctx context.Context, tx *ent.Tx) error {
	if b.Opening == nil {
		return nil
	}
	ids := b.openingRevisions()
	if len(ids) == 0 {
		return nil
	}
	// 每行还需与当前账套、单据号及来源修订逐一对应。
	rows, err := tx.HcmPerImportLine.Query().Where(line.TenantID(b.Store.Keys.tenant), line.RevisionIDIn(ids...)).
		Order(line.ByRevisionID(), line.ByRowNo()).All(ctx)
	if err != nil {
		return err
	}
	batch := b.firstLines(rows)
	if len(batch) == 0 {
		return nil
	}
	return b.openingValues(ctx, tx, batch)
}

// firstLines 缺少首行的提交凭据不得退到后一行，也不能从其他登记借表。
func (b *NameQueueFacts) firstLines(rows []*ent.HcmPerImportLine) map[int64]queueOpening {
	out := map[int64]queueOpening{}
	seen := map[int64]bool{}
	for _, v := range rows {
		if v.RevisionID == nil {
			continue
		}
		d := b.Docs[*v.RevisionID]
		if d == nil || seen[d.RevisionID] || d.BookID != v.BookID {
			continue
		}
		// 已遇到首行就锁定选择，即使凭据不全也不能回退到下一行。
		seen[d.RevisionID] = true
		if opening, ok := queueOpeningLine(d, v); ok {
			out[d.RevisionID] = opening
		}
	}
	return out
}

// openingValues 原表密文按主键序加载，已注销或错误用途的记录不能出现在列表。
func (b *NameQueueFacts) openingValues(ctx context.Context, tx *ent.Tx, batch map[int64]queueOpening) error {
	var links []SecretLink
	var ids []int64
	for _, v := range batch {
		links = append(links, v.ref.Freeze())
		ids = append(ids, v.ref.ID)
	}
	uses, err := b.Store.Uses.readable(ctx, tx, links)
	if err != nil {
		return nil
	}
	// 仅限本批原件，排除外部文件及已清除、正在清除的版本。
	rows, err := tx.HcmPerSecret.Query().Where(s.TenantID(b.Store.Keys.tenant), s.IDIn(ids...), s.Item("TEMP"), s.PurgedAtIsNil(),
		s.EraseState("OPEN"), s.EraseEpoch(0), s.CipherNotNil(), s.ObjectKeyIsNil()).Order(s.ByID()).ForUpdate().All(ctx)
	if err != nil {
		return err
	}
	byID := mapSecrets(rows)
	for _, v := range batch {
		v.read(tx, b, byID[v.ref.ID], uses)
	}
	return nil
}

// read 与 OpeningOriginal 一样要求原单、原命令、用途和稳定密文身份完全一致。
func (v queueOpening) read(tx *ent.Tx, b *NameQueueFacts, row *ent.HcmPerSecret, uses []*ent.HcmPerRetention) {
	u := v.use
	if row == nil || row.CaseID == nil || *row.CaseID != u.Case || row.CommandID == nil || *row.CommandID != u.Command || reference(row).Freeze() != v.ref.Freeze() {
		return
	}
	use := soleReadUse(SecretRead{Ref: v.ref, Book: u.Book, Scope: u.Scope}, uses)
	if use == nil || use.SecretID != v.ref.ID || !usable(use) || !u.sameOpening(use) {
		return
	}
	targetGuard(tx, use)
	// 原表只供名单适配器在本次调用内解析，用后清除。
	raw, err := b.Store.Keys.verify(row)
	defer clear(raw)
	if err != nil {
		return
	}
	q, err := b.Opening(b.Store, v.doc, raw)
	if err == nil && q.Tenant == u.Tenant && q.Name != "" && q.ExcludeRoot == 0 {
		b.Queries[v.doc.RevisionID] = q
	}
}

// openingRevisions 只有自愿提供批量授权的启用名单来源会进入本批。
func (b *NameQueueFacts) openingRevisions() []int64 {
	var ids []int64
	for rev, d := range b.Docs {
		if d.Kind == "REVIEW" {
			ids = append(ids, rev)
		}
	}
	return ids
}

// queueOpeningLine 核实提交命令、原案和名单密封引用。
func queueOpeningLine(d *ent.HcmPerDocket, v *ent.HcmPerImportLine) (queueOpening, bool) {
	if v.CommandID == nil || *v.CommandID <= 0 || v.CaseID == nil || *v.CaseID != d.CaseID {
		return queueOpening{}, false
	}
	var frozen struct {
		Ref SecretRef // 原单的密封引用
	}
	if json.Unmarshal(d.Form, &frozen) != nil || frozen.Ref.Tenant != d.TenantID || frozen.Ref.Item != "TEMP" {
		return queueOpening{}, false
	}
	// 资料用途精确到原提交公司和修订号。
	u := SecretUse{Tenant: d.TenantID, Book: d.BookID, Case: d.CaseID, Command: *v.CommandID, Subject: d.SubjectKey, Company: v.CompanyKey, Scope: fmt.Sprintf("opening:%d", d.RevisionID)}
	return queueOpening{d, frozen.Ref, u}, true
}
