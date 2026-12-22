// 逐项冻结占用、待交接与原批准，所有引用都在当前锁内核实。
package directory

import (
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperhandoff"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// linkOriginal 号码关联原工号修订，合并指向原建档，拆分则关联原合并。
func (c *identityChange) linkOriginal() error {
	id := c.subject.RevisionID
	if c.number != nil {
		id = c.number.RevisionID
	}
	// 反向修订关联的是原合并。
	if c.proof.Value == "SPLIT" {
		prior, err := per.RecordID(c.r.Prior)
		if err != nil {
			return roles.ErrConflict
		}
		id = prior
	}
	return c.originalRevision(id)
}

// originalRevision 禁止跨账套或关联未获批准的原单。
func (c *identityChange) originalRevision(id int64) error {
	r, err := c.Tx.HcmRevision.Query().Where(hcmrevision.ID(id), hcmrevision.TenantID(c.q.Tenant),
		hcmrevision.BookID(c.q.Book), hcmrevision.ApprovalState("APPROVED")).ForShare().Only(c.ctx)
	if ent.IsNotFound(err) {
		return roles.ErrConflict
	}
	if err != nil {
		return err
	}
	// 执行不得改变更正链的上级。
	if c.record != nil && (c.record.CorrectionOfID == nil || *c.record.CorrectionOfID != r.CaseID) {
		return roles.ErrConflict
	}
	c.originalCase = &r.CaseID
	c.digest = orgDigest(c.digest, id, r.CaseID, r.Version)
	return nil
}

// affectedSeats 以任职项的子引用标明名额，纠错不改变实际占用。
func (c *identityChange) affectedSeats(ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	rows, err := c.Tx.HcmPerSeat.Query().Where(hcmperseat.TenantID(c.q.Tenant), hcmperseat.SegmentIDIn(ids...)).
		Order(ent.Asc(hcmperseat.FieldID)).ForShare().All(c.ctx)
	if err != nil {
		return err
	}
	// 历史占用一并列明。
	for _, s := range rows {
		if s.OriginBookID != c.q.Book {
			return roles.ErrForbidden
		}
		c.impact("SEGMENT", fmt.Sprintf("seat-%d", s.ID))
	}
	c.digest = orgDigest(c.digest, rows)
	return nil
}

// priorHandoffs 下游已有项目只生成归属更正依据。排除更正自身创建的交接。
func (c *identityChange) priorHandoffs(jobs []*ent.HcmPerEmployment) error {
	var ids []int64
	for _, j := range jobs {
		if c.affects(j) {
			ids = append(ids, j.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	return c.loadHandoffs(ids)
}

// loadHandoffs 仅在本企业和核准雇佣内回读。
func (c *identityChange) loadHandoffs(ids []int64) error {
	rows, err := c.Tx.HcmPerHandoff.Query().Where(hcmperhandoff.TenantID(c.q.Tenant), hcmperhandoff.EmploymentIDIn(ids...),
		hcmperhandoff.KindNEQ("CORRECTION")).Order(ent.Asc(hcmperhandoff.FieldID)).ForShare().All(c.ctx)
	if err != nil {
		return err
	}
	// 同一原始事实仅能交接核对，不得覆盖已有回执。
	for _, h := range rows {
		if h.BookID != c.q.Book {
			return roles.ErrForbidden
		}
		c.impact("HANDOFF", fmt.Sprintf("prior:%d", h.ID))
	}
	c.digest = orgDigest(c.digest, rows)
	return nil
}
