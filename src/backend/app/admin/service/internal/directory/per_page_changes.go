// 复提交只提示本次获权的变动字段，不交付上一版原值和原件。
package directory

import (
	"encoding/json"
	"go-wind-admin/app/admin/service/internal/data/ent"
	v "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"maps"
	"slices"
)

// submittedChanges 只与本单上一次正式提交比较，跳过未送审的草稿。
func (c *comparison) submittedChanges() error {
	r := c.row
	if r.RevisionNo < 2 {
		return nil
	}
	old, err := c.Tx.HcmRevision.Query().Where(v.TenantID(r.TenantID), v.BookID(r.BookID), v.CaseID(r.CaseID), v.FormKey(r.FormKey), v.RevisionNoLT(r.RevisionNo), v.SubmittedAtNotNil()).Order(ent.Desc(v.FieldRevisionNo)).First(c.ctx)
	if ent.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	// 使用实际冻结的安排，排除任务版本和核验流水引起的变化。
	var prev approvalPayload
	if json.Unmarshal(old.Payload, &prev) != nil {
		return ErrConflict
	}
	c.changedKeys(prev)
	return nil
}

// changedKeys 只传本次可见的键名，顺序固定。
func (c *comparison) changedKeys(prev approvalPayload) {
	before, after := c.changeFields(prev), c.changeFields(c.body)
	for _, field := range slices.Sorted(maps.Keys(after)) {
		if c.allows(field) && before[field] != after[field] {
			c.detail.ChangedFields = append(c.detail.ChangedFields, field)
		}
	}
}

// changeFields 限定可展示的业务项，避免把依据摘要、密文定位变化误报成明文变更。
func (c *comparison) changeFields(p approvalPayload) map[string]string {
	d := p.Data
	out := map[string]string{"date": d.GetArrivalDate(), "company": d.GetEmployerKey(), "store": p.Store, "position": d.GetPositionKey(), "payGroup": d.GetPayGroup(), "relation": d.GetRelation()}
	t := p.Term
	if t == nil {
		return out
	}
	out["date"] = orgDigest(t.Day, t.Last)
	// 按办理类型选取字段，原因等不能按状态权限给出。
	if t.Axis == "GRADE" || t.Axis == "STATUS" {
		out["status"] = t.Value
	}
	if t.Axis == "RELATION" {
		out["relation"] = t.Value
	}
	if c.doc.Kind == "EXIT" {
		out["exitReason"] = t.Value
	}
	return c.targetChanges(out, p)
}

// targetChanges 接收店字段还要通过本次对照的目标侧门店权限。
func (c *comparison) targetChanges(out map[string]string, p approvalPayload) map[string]string {
	if dst := p.Term.Target; dst != nil {
		target := map[string]string{"store": dst.Store, "company": dst.Company, "position": dst.Position, "payGroup": dst.PayGroup, "relation": dst.Relation, "department": p.AssignmentDept}
		for key, value := range target {
			if _, ok := c.detail.After[key]; ok {
				out[key] = value
			} else {
				delete(out, key)
			}
		}
	}
	return out
}
