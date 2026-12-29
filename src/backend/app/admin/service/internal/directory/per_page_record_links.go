// 只有合拆双方权限完整时才显示永久号和续办定位。
package directory

import (
	"encoding/json"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	h "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperresolution"
	v "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
)

// recordLinks 仅交付当前已授权的对象定位。
func (d pageDetail) recordLinks(c recordCandidate) error {
	obj := (&ProfileSession{x: d.workSession}).profileObject(fmt.Sprint(d.row.Org))
	if obj == "" || c.root.PersonNo == "" {
		return nil
	}
	if c.action == "SPLIT" {
		if err := d.reverseRevisions(c); err != nil || len(d.item.SplitRevisions) == 0 {
			return err
		}
	}
	// 办理前重新用双方身份和全部历史工作核实，不接受前端指定权限。
	d.item.RecordObjectId, d.item.PersonNo = obj, c.root.PersonNo
	d.item.Actions = append(d.item.Actions, c.action)
	return d.recordDrafts(c.root.ID)
}

// reverseRevisions 原档只允许指回最近一次已生效合并。
func (d pageDetail) reverseRevisions(c recordCandidate) error {
	numbers := map[int64]string{}
	var ids []int64
	for _, p := range c.children {
		ids = append(ids, p.ID)
		numbers[p.ID] = p.PersonNo
	}
	// 以原合并修订为准，不能把新根的任职修订误用为合并依据。
	rows, err := d.Tx.HcmPerResolution.Query().Where(r.TenantID(d.job.TenantID), r.BookID(d.Actor.BookID), r.OldPersonIDIn(ids...), r.NewPersonID(c.root.ID), r.Kind("MERGE")).Order(ent.Asc(r.FieldID)).Select(r.FieldOldPersonID, r.FieldRevisionID).All(d.ctx)
	if err != nil {
		return err
	}
	d.item.SplitRevisions = map[string]string{}
	for _, row := range rows {
		if n := numbers[valueOf(row.OldPersonID)]; n != "" {
			d.item.SplitRevisions[n] = fmt.Sprint(row.RevisionID)
		}
	}
	return nil
}

// recordDrafts 待补证直接保留原草稿，只有实际经办的同一绑定可以继续。
func (d pageDetail) recordDrafts(id int64) error {
	tenant, book := d.job.TenantID, d.Actor.BookID
	docs, err := d.Tx.HcmPerDocket.Query().Where(h.TenantID(tenant), h.BookID(book), h.Kind("RESOLUTION"), h.Stage("DRAFT"), h.OwnerMember(int64(d.me.MembershipID)), h.OwnerBindingID(d.me.BindingID)).All(d.ctx)
	if err != nil || len(docs) == 0 {
		return err
	}
	var ids []int64
	for _, doc := range docs {
		ids = append(ids, doc.RevisionID)
	}
	// 修订必须仍未送审，退回后不指向旧审批版。
	rows, err := d.Tx.HcmRevision.Query().Where(v.TenantID(tenant), v.BookID(book), v.IDIn(ids...), v.FormKey("resolution"), v.ApprovalState("DRAFT")).Order(ent.Desc(v.FieldID)).All(d.ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		d.addRecordDraft(id, row)
	}
	return nil
}

// addRecordDraft 不透露本人已无权查看的另一方档案。
func (d pageDetail) addRecordDraft(id int64, row *ent.HcmRevision) {
	t := &approvalTicket{ticket: &ticket{workSession: d.workSession, row: row}}
	if json.Unmarshal(row.Payload, &t.body) != nil || t.body.Pair == nil || t.body.Term == nil || t.body.Term.Resolution == nil {
		return
	}
	p := t.body.Pair
	if p.From != id && p.To != id || !d.recordAllowed(t) {
		return
	}
	r := t.body.Term.Resolution
	entry := &api.DailyRecordDraft{CaseId: fmt.Sprint(row.CaseID), RevisionId: fmt.Sprint(row.ID), RevisionNo: fmt.Sprint(row.RevisionNo), Version: fmt.Sprint(row.Version), FromNumber: r.From, ToNumber: r.To, Kind: t.body.Term.Value}
	d.item.RecordDrafts = append(d.item.RecordDrafts, entry)
}
