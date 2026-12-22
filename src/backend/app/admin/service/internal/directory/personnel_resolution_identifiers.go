// 原号码依据与核准变更明细逐项关联，历史有效期不被改写。
package directory

import (
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperidentifier"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperresolution"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// identifiers 所有历史外部键与证件只投影记录引用。
func (c *identityChange) identifiers() error {
	rows, err := c.Tx.HcmPerIdentifier.Query().Where(hcmperidentifier.TenantID(c.q.Tenant),
		hcmperidentifier.PersonIDIn(c.from.ID, c.to.ID)).Order(ent.Asc(hcmperidentifier.FieldID)).ForShare().All(c.ctx)
	if err != nil {
		return err
	}
	c.digest = orgDigest(c.digest, rows)
	// 每项历史号都单独留据。
	for _, r := range rows {
		if err := c.addIdentifier(r); err != nil {
			return err
		}
	}
	if c.proof.Value == "NUMBER" {
		return c.newNumber()
	}
	return nil
}

// addIdentifier 纠错只针对当期的唯一工号。
func (c *identityChange) addIdentifier(r *ent.HcmPerIdentifier) error {
	if r.OriginBookID != c.q.Book {
		return roles.ErrForbidden
	}
	if r.PersonID != c.subject.ID {
		return nil
	}
	// 合并时只引用原行，不更改证件。
	if c.proof.Value != "NUMBER" {
		c.impact("IDENTIFIER", fmt.Sprint(r.ID))
	} else if c.currentNumber(r) {
		if c.number != nil {
			return roles.ErrConflict
		}
		c.number = r
	}
	return nil
}

// currentNumber 有效区间不含终点。
func (c *identityChange) currentNumber(r *ent.HcmPerIdentifier) bool {
	return r.Kind == "STAFF" && r.Namespace == c.proof.Company && r.ValueKey == c.r.OldStaff && r.ReplacedBy == nil &&
		!r.ValidFrom.After(c.q.Day) && (r.ValidUntil == nil || r.ValidUntil.After(c.q.Day))
}

// newNumber 不准占用其他核准号码或冒用已被更正的历史号。
func (c *identityChange) newNumber() error {
	if c.number == nil {
		return roles.ErrConflict
	}
	used, err := c.Tx.HcmPerIdentifier.Query().Where(hcmperidentifier.TenantID(c.q.Tenant), hcmperidentifier.Kind("STAFF"),
		hcmperidentifier.Namespace(c.proof.Company), hcmperidentifier.ValueKey(c.r.NewStaff)).Exist(c.ctx)
	if err != nil {
		return err
	}
	if used {
		return roles.ErrConflict
	}
	// 工号作为文本保留前导零。
	old, next := c.r.OldStaff, c.r.NewStaff
	c.r.Impact = []perstore.ResolutionImpact{{Kind: "IDENTIFIER", Key: fmt.Sprint(c.number.ID), Before: "staff:" + old, After: "staff:" + next, Old: old, New: next}}
	return nil
}

// validatePrior 必须是该人员最近一次生效的合并，不得使用已被拆分的旧修订。
func (c *identityChange) validatePrior() error {
	if c.proof.Value != "SPLIT" {
		return nil
	}
	id, err := per.RecordID(c.r.Prior)
	if err != nil {
		return roles.ErrConflict
	}
	return c.checkMerge(id)
}

// checkMerge 以人员当前最近的合并修订为准。
func (c *identityChange) checkMerge(id int64) error {
	q := c.Tx.HcmPerResolution.Query().Where(hcmperresolution.TenantID(c.q.Tenant), hcmperresolution.BookID(c.q.Book),
		hcmperresolution.OldPersonID(c.to.ID), hcmperresolution.Kind("MERGE"))
	recent, err := q.Clone().Order(ent.Desc(hcmperresolution.FieldID)).First(c.ctx)
	if ent.IsNotFound(err) || err == nil && recent.RevisionID != id {
		return roles.ErrConflict
	}
	if err != nil {
		return err
	}

	// 尚未建修订时仅校验计划反向项，落库前再使用真实修订号核对。
	c.prior, err = q.Where(hcmperresolution.RevisionID(id)).Order(ent.Asc(hcmperresolution.FieldOrdinal)).All(c.ctx)
	if err != nil {
		return err
	}
	return perstore.CheckSplitImpact(c.rows(0), c.prior)
}

// rows 新清单由锁内实际影响项派生，绝不采用客户端行序或归属。
func (c *identityChange) rows(revision int64) []*ent.HcmPerResolution {
	out := make([]*ent.HcmPerResolution, 0, len(c.r.Impact))
	for i, v := range c.r.Impact {
		out = append(out, &ent.HcmPerResolution{TenantID: c.q.Tenant, BookID: c.q.Book, RevisionID: revision, Ordinal: int32(i + 1),
			Kind: c.proof.Value, TargetType: v.Kind, TargetKey: v.Key, OldPersonID: &c.from.ID, NewPersonID: &c.to.ID,
			BeforeRef: v.Before, AfterRef: v.After, ProofRef: c.r.Proof})
	}
	return out
}
