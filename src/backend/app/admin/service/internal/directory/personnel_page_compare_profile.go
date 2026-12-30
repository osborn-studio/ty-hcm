// 姓名和证件申请沿用独立审批授权，文字对照与原件查看分离。
package directory

import (
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	j "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
)

// profileComparison 权限及原资料版本变化后不交付新旧值。
func (c *comparison) profileComparison(p *profilePayload) error {
	if len(p.Works) == 0 || p.Person != valueOf(c.doc.PersonID) || p.Subject != c.doc.SubjectKey {
		return ErrConflict
	}
	if !c.profileMatrix(p) {
		return ErrForbidden
	}
	if _, err := c.approverGrant(p); err != nil {
		return err
	}
	// 共享资料有任一工作发生变动即停止交付。
	if err := c.liveProfileWorks(p); err != nil {
		return err
	}
	if err := c.profileCurrent(p); err != nil {
		return err
	}
	return c.proposalProof(p)
}

// proposalProof 证明的用途和申请修订必须同时有效。
func (c *comparison) proposalProof(p *profilePayload) error {
	if err := c.profileRefs(p); err != nil {
		return err
	}
	// 正式归单的证明仅给定位，仍需查看和展示两次核验。
	if p.Attached {
		set, err := data.ProfileProofSet(c.doc, p.Proof)
		if err != nil || len(set.Files) != 1 {
			return ErrConflict
		}
		v := set.Files[0]
		c.detail.Proof = &api.EntryOriginalRef{AssetId: fmt.Sprint(v.ID), Edition: fmt.Sprint(v.Edition), Category: v.Category}
	}
	return c.proposalValues(p)
}

// proposalValues 仅按审批中的本次字段展示，其他资料不随申请一起放开。
func (c *comparison) proposalValues(p *profilePayload) error {
	store := c.profileNameStore()
	q := data.ProfileComparison{ReadReason: c.allows("opinion"), Doc: c.doc, Field: p.Field, Value: p.Secret, Reason: p.Reason, User: int64(c.Actor.UserID), Binding: c.me.BindingID, Digest: orgDigest(c.doc.RevisionID, c.doc.Version, c.me.BindingID, p.Field)}
	next, note, err := store.CompareProposal(c.ctx, c.Tx, q)
	if err != nil {
		return err
	}
	c.detail.Kind = "IDENTITY"
	if c.allows("opinion") {
		c.detail.Reason = compareText(note)
	}
	// 改名不返回任何证件内容。
	if p.Field == "NAME" {
		name, err := c.compareName()
		if err != nil {
			return err
		}
		c.detail.Before = map[string]string{"name": name}
		c.detail.After = map[string]string{"name": next}
		return nil
	}
	return c.proposalDocument(p, next, q)
}

// proposalDocument 旧件只从本工作有效资料用途读取，用途失效不能回退到旧原件。
func (c *comparison) proposalDocument(p *profilePayload, next string, q data.ProfileComparison) error {
	job, err := c.Tx.HcmPerEmployment.Query().Where(j.TenantID(c.doc.TenantID), j.ID(p.Works[0].Work), j.PersonID(p.Person), j.EmployerKey(c.doc.CompanyKey)).Only(c.ctx)
	if err != nil {
		return err
	}
	c.detail.After = map[string]string{"identity.number": next, "identity.kind": p.Kind}
	// 首次补号没有原号码，不读取旧用途。
	if p.Previous == 0 {
		return nil
	}
	return c.previousDocument(job, q)
}

// previousDocument 原件与证件类型只从核准的这份工作读取。
func (c *comparison) previousDocument(job *ent.HcmPerEmployment, q data.ProfileComparison) error {
	store := c.profileNameStore()
	store.Session = c.Actor
	raw, err := store.DailyDocument(c.ctx, c.Tx, data.DailyDocumentRead{Job: job, Binding: q.Binding, Scope: q.Digest})
	defer clear(raw)
	if err != nil {
		return err
	}
	kind, err := store.DailyKind(c.ctx, c.Tx, job)
	if err != nil {
		return err
	}
	c.detail.Before = map[string]string{"identity.number": string(raw), "identity.kind": kind}
	return nil
}

// relatedCompanies 共用资料和档案按所有涉及公司一次性查版。
func (c *comparison) relatedCompanies(keys []string) []string {
	if c.body.Pair != nil {
		for _, w := range c.body.Pair.Scope {
			keys = append(keys, w.Company)
		}
	}
	if c.body.Profile != nil {
		for _, w := range c.body.Profile.Works {
			keys = append(keys, w.Company)
		}
	}
	return keys
}

// profileMatrix 每个公司、门店的审批列都要允许查看本次所需资料。
func (c *comparison) profileMatrix(p *profilePayload) bool {
	for _, w := range p.Works {
		v, ok := c.fields.Resolve(w.Company, numericStore(w.Store))
		if !ok {
			return false
		}
		for key := range profileReadFields(p.Field) {
			if !v.Matrix.Allows("approvalView", key, false) {
				return false
			}
		}
	}
	return true
}

// liveProfileWorks 更正申请发出后岗位范围变化时必须重新核实。
func (c *comparison) liveProfileWorks(p *profilePayload) error {
	works, err := (&ProfileSession{x: c.workSession}).Works(p.Person, c.Now)
	if err != nil {
		return err
	}
	if len(works) != len(p.Works) {
		return ErrConflict
	}
	for i, w := range works {
		if w.Use.Work != p.Works[i].Work || w.Use.Book != p.Works[i].Book || w.Use.Company != p.Works[i].Company || w.Store != p.Works[i].Store {
			return ErrConflict
		}
	}
	return nil
}
