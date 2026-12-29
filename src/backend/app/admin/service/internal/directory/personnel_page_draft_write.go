// 待发起稿的受理、密封、审计和作废同事务提交。
package directory

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// writePage 已受理请求先重核身份与内容，不重复开单。
func (m *pageDraft) writePage(q *api.EntryPageDraftRequest, action string) (*api.EntryPageDraftReply, error) {
	req := m.pageCommand(q, action)
	digest, err := m.materials.Keys.EntryIntent(int64(m.Actor.TenantID), []byte(req.Digest))
	if err != nil {
		return nil, err
	}
	req.Digest = digest
	old, err := m.prior(req)
	if err != nil {
		return nil, err
	}
	// 新建重放从已提交的命令取得修订号。
	if old != nil {
		return m.replayPage(q, old)
	}
	if action == "SAVE" {
		return m.replacePage(q, req)
	}
	return m.startPage(q, req)
}

// startPage 新建前验证整份办理内容。
func (m *pageDraft) startPage(q *api.EntryPageDraftRequest, req flow.Request) (*api.EntryPageDraftReply, error) {
	if err := m.loadMatrix(); err != nil {
		return nil, err
	}
	if err := m.pageFields(q.Content, true); err != nil {
		return nil, err
	}
	return m.createPage(q, req)
}

// pageCommand 同一经办的同号请求不得通过换店或换单规避查重。
func (m *pageDraft) pageCommand(q *api.EntryPageDraftRequest, action string) flow.Request {
	return flow.Request{TenantID: m.Actor.TenantID, BookID: m.Actor.BookID, ActorKey: m.personnelActor(m.owner.BindingID),
		ActionCode: "PER_PAGE_" + action, ObjectKey: "entry-page", RequestKey: q.RequestId, Digest: orgDigest(q)}
}

// replayPage 只在原稿仍获权时按已核请求重建原版回执。
func (m *pageDraft) replayPage(q *api.EntryPageDraftRequest, cmd *ent.HcmCommand) (*api.EntryPageDraftReply, error) {
	if err := m.loadPage(cmd.ResultRef); err != nil {
		return nil, err
	}
	if err := m.receiptKey(q.Target); err != nil {
		return nil, err
	}
	if err := m.loadMatrix(); err != nil {
		return nil, err
	}
	if err := m.pageFields(q.Content, false); err != nil {
		return nil, err
	}
	// 受理版本只由原请求与固定的版本推进规则确定。
	if q.Target == nil {
		return m.pageReply(q.Content, 1), nil
	}
	v, err := per.RecordID(q.Target.ExpectedVersion)
	if err != nil {
		return nil, err
	}
	return m.pageReply(q.Content, v+1), nil
}

// receiptKey 发单已消耗草稿，补收时只用受理过的相同请求还原原登记号。
func (m *pageDraft) receiptKey(t *api.PersonnelDraftRequest) error {
	if m.doc.Stage == "DRAFT" {
		_, err := m.active(t)
		return err
	}
	// 新建号由本次请求号确定，保存则须属于同一单同一修订。
	if t != nil {
		if t.SourceVersion != fmt.Sprint(m.row.CaseID) || t.RevisionId != fmt.Sprint(m.row.ID) {
			return roles.ErrConflict
		}
		m.key = t.SourceKey
	}
	return nil
}

// createPage 复用建单步骤，只登记待发起稿。
func (m *pageDraft) createPage(q *api.EntryPageDraftRequest, req flow.Request) (*api.EntryPageDraftReply, error) {
	reg := data.EntryRegistration{Tenant: m.Actor.TenantID, Book: m.Actor.BookID, Company: m.company, Issuer: m.owner.MemberID}
	issue := data.EntryIssue{Registration: reg, Store: m.org, Binding: m.owner.BindingID}
	row, err := issue.NewPageDraft(m.ctx, m.Tx)
	if err != nil {
		return nil, err
	}
	m.row = row
	// 先建立原单索引，随后在同一事务绑定受控内容。
	m.doc, err = m.Tx.HcmPerDocket.Create().SetTenantID(row.TenantID).SetBookID(row.BookID).SetCaseID(row.CaseID).SetRootCaseID(row.CaseID).
		SetRevisionID(row.ID).SetKind("ENTRY").SetSubjectKey(EntrySubject(row.TenantID, m.key)).SetCompanyKey(m.company).SetOrgID(int64(m.org)).
		SetOwnerMember(row.OwnerMemberID).SetOwnerBindingID(row.OwnerBindingID).SetStage("DRAFT").SetFillMode("NONE").SetFillEpoch(1).
		SetAllowedFields([]byte("[]")).SetBasisDigest(req.Digest).SetForm([]byte("{}")).Save(m.ctx)
	if err != nil {
		return nil, err
	}
	return m.sealPage(q.Content, req)
}

// replacePage 覆盖旧稿前重新查验所有旧字段与本次写入的权限。
func (m *pageDraft) replacePage(q *api.EntryPageDraftRequest, req flow.Request) (*api.EntryPageDraftReply, error) {
	if err := m.loadPage(q.Target.RevisionId); err != nil {
		return nil, err
	}
	ref, err := m.active(q.Target)
	if err != nil {
		return nil, err
	}
	// 不能用修改内容的方式跨公司或跨门店。
	if q.Content.Terms.Store != m.store || q.Content.Terms.Company != m.company {
		return nil, roles.ErrConflict
	}
	if err = m.loadMatrix(); err != nil {
		return nil, err
	}
	if q.Target.ExpectedVersion != fmt.Sprint(m.row.Version) {
		return m.latestPage(q.Target, true)
	}
	return m.overwritePage(q, ref, req)
}

// overwritePage 整稿替换核验双方的完整字段。
func (m *pageDraft) overwritePage(q *api.EntryPageDraftRequest, ref pageRef, req flow.Request) (*api.EntryPageDraftReply, error) {
	// 旧值也受保护，不能通过省略来删除无权修改的字段。
	prior, err := m.openPage(ref)
	if err != nil {
		return nil, err
	}
	if prior.RehireEmploymentNo != q.Content.RehireEmploymentNo {
		return nil, roles.ErrConflict
	}
	if err = m.pageFields(prior, true); err != nil {
		return nil, err
	}
	if err = m.pageFields(q.Content, true); err != nil {
		return nil, err
	}
	// 先推进修订，密封或更新索引失败整笔回滚。
	if err = m.advancePage("SAVE"); err != nil {
		return nil, err
	}
	return m.sealPage(q.Content, req)
}

// advancePage 使用固定流程核对版本、原经办人和待发起状态，保留空载荷供正式发单解码。
func (m *pageDraft) advancePage(action string) error {
	row := m.row
	edit := perstore.DraftEdit{Actor: m.owner, OwnerKey: m.owner.PersonKey, Action: action, Number: row.RevisionNo, Version: row.Version, Payload: m.doc.Form, Now: m.Now}
	next, err := edit.Next(row)
	if err != nil {
		return entryEditError(err)
	}
	m.row, err = m.Tx.HcmRevision.UpdateOne(row).Where(r.Version(row.Version), r.ApprovalState("DRAFT")).SetVersion(next.Version).
		SetApprovalState(next.State).SetUpdatedAt(m.Now).Save(m.ctx)
	if ent.IsNotFound(err) {
		return roles.ErrConflict
	}
	return err
}

// sealPage 命令号、引用、审计和两份版本共同提交。
func (m *pageDraft) sealPage(content *api.EntryPageContent, req flow.Request) (*api.EntryPageDraftReply, error) {
	cmd, err := m.record(req, fmt.Sprint(m.row.ID), "COMPLETED")
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(content)
	if err != nil {
		return nil, err
	}
	defer clear(raw)
	// 不把正文或明文摘要放进办理索引。
	doc := m.doc
	use := data.SecretUse{Tenant: doc.TenantID, Book: doc.BookID, Command: cmd.ID, Case: doc.CaseID, Company: m.company, Subject: doc.SubjectKey, Scope: fmt.Sprintf("ENTRY/%d/PAGE/%d", m.row.ID, cmd.ID)}
	ref, err := m.materials.Write(m.ctx, m.Tx, data.SecretWrite{Use: use, Item: "OFFER", Plain: raw})
	if err != nil {
		return nil, err
	}
	if err = m.bindPage(content, ref, cmd); err != nil {
		return nil, err
	}
	return m.pageReply(content, m.row.Version), nil
}

// bindPage 生效日尚未填写时不留上次输入，首版保持版本一。
func (m *pageDraft) bindPage(content *api.EntryPageContent, ref data.SecretRef, cmd *ent.HcmCommand) error {
	form, err := json.Marshal(pageRef{Key: m.key, Content: ref.ID, Rehire: content.RehireEmploymentNo})
	if err != nil {
		return err
	}
	u := m.Tx.HcmPerDocket.UpdateOne(m.doc).Where(d.Version(m.doc.Version), d.Stage("DRAFT")).SetForm(form).
		SetUpdatedAt(m.Now).SetBasisDigest(cmd.RequestDigest)
	if m.row.Version > 1 {
		u.AddVersion(1)
	}
	if err = m.indexDate(u, content.Terms.Start); err != nil {
		return err
	}
	_, err = m.log(cmd, caseRef(m.row.CaseID), workLog{Revision: m.row.RevisionNo, Before: m.row.Version - 1, After: m.row.Version, Receipt: "DRAFT"})
	return err
}

// indexDate 可缺省日期，填写后按日历保存。
func (m *pageDraft) indexDate(u *ent.HcmPerDocketUpdateOne, start string) error {
	// 日期仅用于已授权的列表查询。
	if start != "" {
		day, err := time.Parse(time.DateOnly, start)
		if err != nil {
			return roles.ErrInvalid
		}
		u.SetEffectiveOn(day)
	} else {
		// 旧日期被移除时一并清空索引。
		u.ClearEffectiveOn()
	}
	return u.Exec(m.ctx)
}

// VoidPageDraft 复用原删除请求，当前修订作废即触发原有资料保留期。
func (s SelfAccess) VoidPageDraft(ctx context.Context, q *api.PersonnelDraftRequest) (*api.PersonnelDraftReply, error) {
	if !q.GetConfirm() || !validKey(q.GetRequestId()) {
		return nil, roles.ErrInvalid
	}
	target := &api.PersonnelDraftRequest{Origin: q.Origin, ObjectId: q.ObjectId, SourceKey: q.SourceKey, SourceVersion: q.SourceVersion,
		RevisionId: q.RevisionId, RevisionNo: q.RevisionNo, ExpectedVersion: q.ExpectedVersion}
	if !validPageTarget(target) {
		return nil, roles.ErrInvalid
	}
	// 只在本次有权的账号事务中读取。
	return personnelWork(ctx, s, personnelCommand, func(w *workSession) (*api.PersonnelDraftReply, error) {
		m, err := w.pageSession(s, q.ObjectId)
		if err != nil {
			return nil, err
		}
		if err = m.loadPage(q.RevisionId); err != nil {
			return nil, err
		}
		m.input = q
		return m.voidPage(target)
	})
}

// voidPage 仅当前待发起版本可丢弃，保留密文计期依据。
func (m *pageDraft) voidPage(t *api.PersonnelDraftRequest) (*api.PersonnelDraftReply, error) {
	req := m.entryRequest("VOID")
	old, err := m.prior(req)
	if err != nil {
		return nil, err
	}
	if old == nil {
		if err = m.retirePage(t); err != nil {
			return nil, err
		}
	}
	// 已确认作废的回执仅保留标识和终态。
	row := m.row
	out := &api.PersonnelDraftReply{CaseId: fmt.Sprint(row.CaseID), RevisionId: t.RevisionId, RevisionNo: t.RevisionNo, State: row.ApprovalState, Version: fmt.Sprint(row.Version)}
	if old == nil {
		err = m.recordEntry(req, out)
	}
	return out, err
}

// retirePage 仅解除页面引用，保留计期依据。
func (m *pageDraft) retirePage(t *api.PersonnelDraftRequest) error {
	if _, err := m.active(t); err != nil || t.ExpectedVersion != fmt.Sprint(m.row.Version) {
		return roles.ErrConflict
	}
	if err := m.advancePage("VOID"); err != nil {
		return err
	}
	// 作废时间由保留流程按修订状态回读。
	return m.Tx.HcmPerDocket.UpdateOne(m.doc).Where(d.Stage("DRAFT"), d.Version(m.doc.Version)).SetStage("CANCELLED").
		SetForm([]byte("{}")).AddVersion(1).SetUpdatedAt(m.Now).Exec(m.ctx)
}
