// 待发起稿允许缺入职日，不参加审批规则解析，也不向他人交付页面草稿编辑定位。
package directory

import (
	"encoding/json"
	"fmt"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// unissuedReference 只解码草稿索引的两项受控定位。
type unissuedReference struct {
	Number  string `json:"pageNumber"`         // 系统登记号
	Content int64  `json:"pageContent,string"` // 草稿密文
}

// pageRevisions 审批修订和待发起修订分别装载，不依赖日期或已填写的岗位。
func (x *workSession) pageRevisions(docs []*ent.HcmPerDocket, byID map[int64]*ent.HcmCase) ([]*approvalTicket, error) {
	ids, pending := pageRevisionIDs(docs)
	owners, err := x.caseOwners(byID)
	if err != nil {
		return nil, err
	}
	// 正式审批和未发起稿使用同一份原单归属。
	var all []*approvalTicket
	if len(ids) > 0 {
		all, err = x.approvalBatch(ids, byID, owners, true)
	}
	if err != nil || len(pending) == 0 {
		return all, err
	}
	drafts, err := x.unissuedCases(pending, byID, owners)
	return append(all, drafts...), err
}

// pageRevisionIDs 未发起稿只按草稿条件取回，不能进入正式审批。
func pageRevisionIDs(docs []*ent.HcmPerDocket) ([]int64, []int64) {
	var ids, pending []int64
	for _, d := range docs {
		if d.Kind == "ENTRY" && d.Stage == "DRAFT" && d.WriterRef == nil {
			pending = append(pending, d.CaseID)
		} else {
			ids = append(ids, d.CaseID)
		}
	}
	return ids, pending
}

// unissuedCases 当前原单、经办和两级资料矩阵按同一批公司核实。
func (x *workSession) unissuedCases(ids []int64, byID map[int64]*ent.HcmCase, owners map[int64]*caseOwners) ([]*approvalTicket, error) {
	revs, err := x.Tx.HcmRevision.Query().Where(r.TenantID(int64(x.Actor.TenantID)), r.BookID(x.Actor.BookID), pageVersions(ids, byID), r.ApprovalState("DRAFT"), r.FormKey("entry")).
		Select(r.FieldID, r.FieldCaseID, r.FieldRevisionNo, r.FieldVersion, r.FieldApprovalState, r.FieldFormKey, r.FieldFlowRuleID, r.FieldSubjectKey, r.FieldOwnerBindingID, r.FieldOwnerMemberID, r.FieldTenantID, r.FieldBookID).All(x.ctx)
	if err != nil {
		return nil, err
	}
	// 保留当前账户可读的待发起稿，不将引用交给申请人以外的登录人。
	return x.unissuedTickets(revs, byID, owners)
}

// unissuedTickets 缺失或越界引用不构造任何可办理操作。
func (x *workSession) unissuedTickets(revs []*ent.HcmRevision, cases map[int64]*ent.HcmCase, owners map[int64]*caseOwners) ([]*approvalTicket, error) {
	var out []*approvalTicket
	var companies []string
	for _, row := range revs {
		c, o := cases[row.CaseID], owners[row.CaseID]
		if c == nil || o == nil || c.CurrentNo != row.RevisionNo {
			continue
		}
		// 先核对草稿原始归属，再收集该公司的授权。
		t := &approvalTicket{ticket: &ticket{workSession: x, record: c, row: row}, owners: o}
		if !t.unissuedTicket() {
			continue
		}
		out = append(out, t)
		companies = append(companies, c.CompanyKey)
	}
	return x.unissuedColumns(out, companies)
}

// unissuedColumns 只需授权列，不召集审批候选或读取正式原件。
func (x *workSession) unissuedColumns(out []*approvalTicket, companies []string) ([]*approvalTicket, error) {
	if len(out) == 0 {
		return nil, nil
	}
	versions, err := perstore.LoadFieldVersions(x.ctx, x.Tx.Client(), int64(x.Actor.TenantID), companies)
	if err != nil {
		return nil, err
	}
	for _, t := range out {
		t.pool.fields, _ = versions.Resolve(t.record.CompanyKey, t.pool.docket.OrgID)
	}
	return out, nil
}

// unissuedTicket 用业务日核验店内办理资格，不用当天补写缺失的入职日。
func (t *approvalTicket) unissuedTicket() bool {
	d, owner := t.owners.docket, t.owners.forRevision(t.row)
	var ref unissuedReference
	if json.Unmarshal(d.Form, &ref) != nil || ref.Content <= 0 || ref.Number == "" || d.SubjectKey != EntrySubject(d.TenantID, ref.Number) {
		return false
	}
	day, err := t.businessToday()
	if err != nil || owner.BindingID == 0 {
		return false
	}
	store := fmt.Sprint(d.OrgID)
	// 对象必须可以从正式授权目录单独解析。
	t.pool = &personnelTaskPool{docket: d}
	t.body.entryPayload = entryPayload{Owner: owner.PersonKey, Store: store, Object: t.issuedObject(store), Data: &api.PersonnelDraftData{EmployerKey: &d.CompanyKey, ArrivalDate: &day}}
	return t.body.Object != "" && t.decodeProgress(owner) && t.matchesDocket(d)
}

// draftLocation 目标与页面草稿回执同构，重新打开时仍要核验版本。
func (p *pageTicket) draftLocation() {
	d, r := p.doc, p.row
	if d.Stage != "DRAFT" || d.Kind != "ENTRY" || !p.item.Mine {
		return
	}
	var ref unissuedReference
	if json.Unmarshal(d.Form, &ref) == nil && ref.Content > 0 && d.SubjectKey == EntrySubject(d.TenantID, ref.Number) {
		r.DraftTarget = &api.PersonnelDraftRequest{Origin: "PAGE", ObjectId: p.t.body.Store, SourceKey: ref.Number, SourceVersion: r.CaseId, RevisionId: r.RevisionId, RevisionNo: r.RevisionNo, ExpectedVersion: r.Version}
	}
}
