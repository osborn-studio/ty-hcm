// 合拆在办按冻结的两个自然人键检索，不依赖生效后才建立的归根关系。
package perstore

import (
	"context"
	"encoding/json"

	"entgo.io/ent/dialect/sql"
	"entgo.io/ent/dialect/sql/sqljson"
	"go-wind-admin/app/admin/service/internal/data/ent"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmperclaim"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
)

// resolutionSides 只取本企业与两侧任一当前根或旧键有关的合拆修订。单独改工号不扩展主体。
func (x *matterScope) resolutionSides() predicate.HcmRevision {
	keys := make([]any, 0, len(x.keys))
	for _, key := range x.keys {
		keys = append(keys, key)
	}
	return r.And(r.TenantID(x.next.Tenant), r.CaseIDNEQ(x.next.ID), r.FormKey("resolution"), func(s *sql.Selector) {
		column := s.C(r.FieldPayload)
		s.Where(sqljson.ValueIn(column, []any{"MERGE", "SPLIT"}, sqljson.Path("Term", "value"), sqljson.Unquote(true)))
		// 按原修订的锁内人员键匹配，不能拿永久号或经办人的人员键代替。
		s.Where(sql.Or(sqljson.ValueIn(column, keys, sqljson.Path("Term", "resolution", "fromKey"), sqljson.Unquote(true)),
			sqljson.ValueIn(column, keys, sqljson.Path("Term", "resolution", "toKey"), sqljson.Unquote(true))))
	})
}

// reverseResolution 保留原单的当前修订和阶段筛选，旧修订不会因另一方命中而重新占位。
func (x *matterScope) reverseResolution(s *sql.Selector) {
	s.Where(sql.In(s.C(d.FieldRevisionID), eligible(r.Table, r.FieldID, x.resolutionSides())))
}

// legacyResolutions 旧审批没有办理登记，按仍开放的受理来源找回。已有登记则只看原单阶段。
func (x *matterScope) legacyResolutions(ctx context.Context, tx *ent.Tx) error {
	open := c.And(c.TenantID(x.next.Tenant), c.SourceSystem("PER_TERM"), c.SourceKind("RESOLUTION"), c.State("OPEN"))
	rows, err := tx.HcmRevision.Query().Where(x.resolutionSides(), func(s *sql.Selector) {
		s.Where(sql.In(s.C(r.FieldID), eligible(c.Table, c.FieldRevisionID, open)))
		s.Where(sql.NotIn(s.C(r.FieldCaseID), eligible(d.Table, d.FieldCaseID, d.TenantID(x.next.Tenant))))
	}).ForShare().All(ctx)
	if err != nil {
		return err
	}
	// 只还原合拆双方，不为旧审批补造新办理登记。
	for _, row := range rows {
		var body matterPayload
		if json.Unmarshal(row.Payload, &body) != nil || body.Term == nil || body.Term.Axis != "RESOLUTION" || body.Term.Resolution == nil {
			return flow.ErrConflict
		}
		m, err := body.resolutionMatter(per.Matter{ID: row.CaseID, Tenant: row.TenantID, Subject: body.Term.Resolution.FromKey, Stage: "PENDING"})
		if err != nil {
			return err
		}
		x.appendRelated(m)
	}
	return nil
}

// appendRelated 从另一端发起时先换向，再把旧键归到本次主体，避免两端变成同一人。
func (x *matterScope) appendRelated(m per.Matter) {
	if m.Other == x.next.Subject {
		m.Other = m.Subject
	}
	m.Subject = x.next.Subject
	x.rows = append(x.rows, m)
}
