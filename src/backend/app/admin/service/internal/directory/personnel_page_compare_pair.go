// 归属审批沿用双侧审核清单，不签发新的核对凭据。
package directory

import (
	"encoding/json"
	"fmt"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
)

// pairDetails 只允许双侧授权通过的当前终审人读取已核实的归属。
func (c *comparison) pairDetails() error {
	if err := c.verifyPairSource(); err != nil {
		return err
	}
	proof, err := c.pair.readEvidence(c.row.ID, "SUBMITTER")
	if err != nil {
		return err
	}
	c.pair.plan = proof.Plan
	inventory, err := c.pair.inspectPair()
	if err != nil {
		return err
	}
	// 对照页不承担核对操作，摘要仅由原核对接口发放。
	inventory.Basis = ""
	c.detail.Kind, c.detail.Pair = inventory.Kind, inventory
	c.pairChecks(proof)
	if err = c.pairLabels(inventory); err != nil {
		return err
	}
	return c.pairNote()
}

// pairChecks 归属选择使用方向，证件引用、临时输入与凭据均不返回。
func (c *comparison) pairChecks(proof pairEvidence) {
	if !c.allows("verification") {
		return
	}
	c.detail.Checks = map[string]string{}
	for key, f := range map[string]ResolutionFile{"FROM": proof.From, "TO": proof.To} {
		if f.Verified {
			c.detail.Checks[key] = "已核验"
		}
		if proof.Selected > 0 && proof.Selected == f.Document {
			c.detail.Selected = compareText(key)
		}
	}
	// 不选号的合并仅转移记录。
	if proof.Selected == 0 && c.detail.Kind == "MERGE" {
		c.detail.Selected = compareText("RECORD_ONLY")
	}
}

// pairLabels 每一侧按历史涉及的门店收紧资料权限，两档共用一次中文名称查询。
func (c *comparison) pairLabels(p *api.RecordPairInventory) error {
	var b pairNames
	for _, archive := range []*api.RecordPairArchive{p.FromArchive, p.ToArchive} {
		for _, j := range archive.Jobs {
			b.addJob(c, j)
		}
	}
	// 公司工号在涉及门店全部可见时才能显示。
	for _, item := range p.Companies {
		if !c.pairField(item.Company, "staffNo") {
			item.StaffNumber = ""
		}
		b.addCompany(c, &item.Company)
	}
	return b.fill(c)
}

// fill 按收集顺序对应回填双档名称。
func (b *pairNames) fill(c *comparison) error {
	rows, err := c.compareLabels(c.body.Term.Day, b.rows)
	if err != nil {
		return err
	}
	for i, r := range rows {
		if b.rows[i].Store != "" {
			*b.refs[i] = r.Store
		} else {
			*b.refs[i] = r.Company
		}
	}
	return nil
}

// pairField 按同一公司下原工作涉及的所有门店核对可见列。
func (c *comparison) pairField(company, key string) bool {
	found := false
	for _, w := range c.body.Pair.Scope {
		if w.Company != company {
			continue
		}
		f, ok := c.fields.Resolve(company, numericStore(w.Store))
		if !ok || !f.Matrix.Allows("approvalView", key, false) {
			return false
		}
		found = true
	}
	return found
}

// pairNames 保存批查的门店、公司以及与之同序的输出位置。
type pairNames struct {
	rows []data.NameKeys // 待翻译的键
	refs []*string       // 输出字段
}

// addJob 任职起止与现号独立核权。
func (b *pairNames) addJob(c *comparison, j *api.RecordPairJob) {
	if !c.pairField(j.Company, "staffNo") {
		j.StaffNumber = ""
	}
	if !c.pairField(j.Company, "date") {
		j.ValidFrom, j.ValidUntil = "", ""
	}
	if !c.pairField(j.Company, "store") {
		j.Stores = nil
	}
	for i, store := range j.Stores {
		b.rows = append(b.rows, data.NameKeys{Company: j.Company, Store: store})
		b.refs = append(b.refs, &j.Stores[i])
	}
	b.addCompany(c, &j.Company)
}

// addCompany 对未授权公司不保留内部键。
func (b *pairNames) addCompany(c *comparison, company *string) {
	if !c.pairField(*company, "company") {
		*company = ""
		return
	}
	b.rows = append(b.rows, data.NameKeys{Company: *company})
	b.refs = append(b.refs, company)
}

// pairNote 锁定原受理命令后沿既有用途核对保留期和登记查阅。
func (c *comparison) pairNote() error {
	if !c.allows("opinion") {
		return nil
	}
	var form struct {
		Reason int64 `json:"reason"` // 本修订受理时密封的原因
	}
	if json.Unmarshal(c.doc.Form, &form) != nil || form.Reason <= 0 {
		return ErrConflict
	}
	d := c.doc
	row, err := c.Tx.HcmPerSecret.Query().Where(s.TenantID(d.TenantID), s.CaseID(d.CaseID), s.ID(form.Reason), s.Item("REASON")).Select(s.FieldCommandID).Only(c.ctx)
	if err != nil {
		return err
	}
	// 解封不复用其它核对用途。
	u := data.SecretUse{Tenant: d.TenantID, Book: d.BookID, Command: valueOf(row.CommandID), Case: d.CaseID, Scope: fmt.Sprintf("resolution:%d:reason", d.RevisionID)}
	q := data.SecretRead{Ref: data.SecretRef{ID: form.Reason}, User: int64(c.Actor.UserID), Binding: c.me.BindingID}
	note, err := c.nameStore().OwnershipReason(c.ctx, c.Tx, u, q)
	c.detail.Reason = compareText(note)
	return err
}
