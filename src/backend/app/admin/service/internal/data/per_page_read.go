// 人事列表只在核权后的整批原单上解开本次需要的姓名和安排，绝不落地明文。
package data

import (
	"context"
	"encoding/json"
	"fmt"

	"go-wind-admin/app/admin/service/internal/data/ent"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/roles"
)

// PageRead 仅由列表内已核权的行构造。
type PageRead struct {
	Doc      *ent.HcmPerDocket // 真实单据和受控引用
	Stage    string            // 已结合执行结论的列表阶段
	Name     bool              // 允许读取姓名
	Offer    bool              // 允许读取用工类型或岗位
	Employee string            // 仅供本次完整匹配
	Position string            // 原岗位
	Relation string            // 用工类型
	Commands map[int64]int64   // 本修订实际退回命令
	Visible  map[string]bool   // 允许展示缺项的字段
	Missing  []string          // 当前原单缺项键
	Notes    map[string]string // 按核验命令还原的退回说明
	form     FormContent       // 本单填写版
}

// PageEntries 先收拢已授权引用，再按用途批量核实归属和留存状态。
func (r SecretRepo) PageEntries(ctx context.Context, tx *ent.Tx, rows []*PageRead) error {
	if len(rows) == 0 {
		return nil
	}
	tenant := rows[0].Doc.TenantID
	ids, err := pageReferences(rows, tenant)
	if err != nil {
		return err
	}
	// 本人尚未保存时仍可按开户姓名区分原单，姓名权限不依赖岗位权限。
	if err = pendingNames(ctx, tx, rows); err != nil || len(ids) == 0 {
		return err
	}
	return r.readPageSecrets(ctx, tx, rows, ids)
}

// readPageSecrets 仅核对本批获准读取的资料和用途。
func (r SecretRepo) readPageSecrets(ctx context.Context, tx *ent.Tx, rows []*PageRead, ids []int64) error {
	tenant := rows[0].Doc.TenantID
	if r.Keys == nil {
		return errSecretFault
	}
	// 已清除或已撤用的密文不参与检索。
	records, err := tx.HcmPerSecret.Query().Where(s.TenantID(tenant), s.IDIn(ids...), s.ItemIn("NAME", "OFFER", "REASON"), s.EraseState("OPEN"), s.PurgedAtIsNil(), s.EraseEpoch(0), s.CipherNotNil()).Order(s.ByID()).ForShare().All(ctx)
	if err != nil || len(records) == 0 {
		return err
	}
	batch, err := r.pageNoteUses(ctx, tx, records)
	if err != nil {
		return err
	}
	return r.readPages(tx, rows, batch)
}

// readPages 在内存按每个原单核对用途。
func (r SecretRepo) readPages(tx *ent.Tx, rows []*PageRead, batch map[int64]unsealBatch) error {
	for _, v := range rows {
		if err := v.readPage(tx, r, batch); err != nil {
			return err
		}
	}
	return nil
}

// pageReferences 不加载任何没有字段权限的原文。
func pageReferences(rows []*PageRead, tenant int64) ([]int64, error) {
	var ids []int64
	for _, p := range rows {
		d := p.Doc
		if d.TenantID != tenant || d.Kind != "ENTRY" || json.Unmarshal(d.Form, &p.form) != nil {
			return nil, roles.ErrConflict
		}
		ids = append(ids, p.questionRefs()...)
		if d.Stage == "DRAFT" {
			p.loadDraftRef()
		}
		// 只按授权获取该单的姓名和安排。
		if id := p.form.Fields["name"].Ref; p.Name && id > 0 {
			ids = append(ids, id)
		}
		if p.Offer && p.form.Offer > 0 {
			ids = append(ids, p.form.Offer)
		}
	}
	return ids, nil
}

// sharedPageUses 仅用于不会更新用途的列表和工作台，允许同时查看，与清除仍互斥。
func sharedPageUses(ctx context.Context, tx *ent.Tx, tenant int64, ids []int64) ([]*ent.HcmPerRetention, error) {
	return orderedUses(tx, tenant, ids).ForShare().All(ctx)
}

// pageUses 所有用途一次判定后按密文编号分组，避免逐个扫描全集。
func (r SecretRepo) pageUses(ctx context.Context, tx *ent.Tx, rows []*ent.HcmPerSecret) (map[int64]unsealBatch, error) {
	_, links := (EntryUnsealQuery{}).groupBatch(rows)
	uses, err := r.Uses.checkBatch(ctx, tx, links, readPolicy{lock: sharedPageUses, optional: true})
	if err != nil {
		return nil, err
	}
	out := map[int64]unsealBatch{}
	for _, row := range rows {
		out[row.ID] = unsealBatch{byID: map[int64]*ent.HcmPerSecret{row.ID: row}}
	}
	// 每条用途只进入对应密文的核对范围。
	for _, u := range uses {
		b := out[u.SecretID]
		b.uses = append(b.uses, u)
		out[u.SecretID] = b
	}
	// 未获得当前用途的记录不进入解封，也不影响其他获权行。
	for id, b := range out {
		if len(b.uses) == 0 {
			delete(out, id)
		}
	}
	return out, nil
}

// readPage 复用单项解封的姓名与原单用途核对。共用档案值由正式档案投影。
func (p *PageRead) readPage(tx *ent.Tx, r SecretRepo, batch map[int64]unsealBatch) error {
	if err := p.notes(r, batch); err != nil {
		return err
	}
	id := p.form.Fields["name"].Ref
	if b, ok := batch[id]; ok && p.Name && viewID(b.byID[id].CaseID, p.Doc.CaseID) {
		b.query = EntryUnsealQuery{Docket: p.Doc, Form: EntryForm{Content: p.form}}
		values, err := b.values(tx, r, []string{"name"})
		if err != nil {
			return err
		}
		p.Employee = values["name"]
	}
	// 选择安排时不向调用方返回工资及证件资料。
	if b, ok := batch[p.form.Offer]; ok && p.Offer {
		return p.readTerms(r, b)
	}
	return nil
}

// readTerms 原单、企业、公司、本人和有效用途必须全部一致。
func (p *PageRead) readTerms(r SecretRepo, b unsealBatch) error {
	d := p.Doc
	row := b.byID[p.form.Offer]
	if row.Item != "OFFER" || !viewID(row.CaseID, d.CaseID) {
		return roles.ErrConflict
	}
	for _, use := range b.uses {
		if !usable(use) || !viewID(use.CaseID, d.CaseID) || use.BookID != d.BookID || use.SubjectKey == nil || *use.SubjectKey != d.SubjectKey || use.CompanyKey == nil || *use.CompanyKey != d.CompanyKey {
			continue
		}
		return p.readArrangement(r, row)
	}
	return nil
}

// readArrangement 只投影两个获准的安排字段。
func (p *PageRead) readArrangement(r SecretRepo, row *ent.HcmPerSecret) error {
	raw, err := r.Keys.verify(row)
	defer clear(raw)
	if err != nil {
		return err
	}
	if p.Doc.Stage == "DRAFT" {
		return p.draftValues(raw)
	}
	v, err := decodeOffer(raw)
	if err != nil {
		return err
	}
	p.Position, p.Relation = v.Arrangement.Position, v.Arrangement.Relation
	return nil
}

// loadDraftRef 待发起稿姓名和用工安排共用一个临时密文。
func (p *PageRead) loadDraftRef() {
	var ref struct {
		Content int64 `json:"pageContent,string"` // 唯一有效临时引用
	}
	if json.Unmarshal(p.Doc.Form, &ref) == nil {
		p.form.Offer = ref.Content
		p.Offer = p.Offer || p.Name
	}
}

// draftValues 只解码可列示的草稿字段，不解析工资或登录名。
func (p *PageRead) draftValues(raw []byte) error {
	var v struct {
		Name  string // 草稿员工姓名
		Terms struct {
			Store      string // 已选门店
			Company    string // 已选公司
			Position   string // 暂存岗位
			Employment string // 暂存用工类型
		} // 未发出的安排
	}
	if json.Unmarshal(raw, &v) != nil || v.Terms.Store != fmt.Sprint(p.Doc.OrgID) || v.Terms.Company != p.Doc.CompanyKey {
		return roles.ErrConflict
	}
	// 仅本次允许显示的姓名参与完整匹配。
	if p.Name {
		p.Employee = v.Name
	}
	p.Position, p.Relation = v.Terms.Position, v.Terms.Employment
	return nil
}
