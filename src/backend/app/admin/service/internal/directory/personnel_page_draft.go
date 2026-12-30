// 页面待发起单复用发单的门店核权和企业锁，资料正文独立密封。
package directory

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// pendingPageDraft 仅在草稿归属和修订一致时跳过尚未进入正式审批的上传材料和待发起稿。
func pendingPageDraft(row *ent.HcmRevision, owners *caseOwners) bool {
	if owners == nil || owners.docket == nil || owners.docket.RevisionID != row.ID {
		return false
	}
	d := owners.docket
	// 资料更正上传完成后才由提交命令冻结为正式申请。此时草稿主体仍是员工而非门店。
	if row.FormKey == "profile" && d.Kind == "IDENTITY" {
		return profileMaterialPending(row, d)
	}
	if row.FormKey != "entry" || string(row.Payload) != "{}" {
		return false
	}
	return d.Kind == "ENTRY" && d.WriterRef == nil &&
		(d.Stage == "DRAFT" && row.ApprovalState == "DRAFT" || d.Stage == "CANCELLED" && row.ApprovalState == "VOID")
}

// pageDraft 仅存在于当前已授权事务。
type pageDraft struct {
	*entrySession                   // 门店和经办人
	materials     data.SecretRepo   // 企业资料仓储
	matrix        per.FieldMatrix   // 已发布资料版
	org           uint32            // 当前门店
	key           string            // 系统分配的登记号
	row           *ent.HcmRevision  // 当前修订
	doc           *ent.HcmPerDocket // 当前办理稿
}

// validPageTarget 页面目标只允许服务器签发的定位字段。
func validPageTarget(t *api.PersonnelDraftRequest) bool {
	if t.GetOrigin() != "PAGE" || t.Data != nil || t.RequestId != "" || t.UpdateMask != "" || t.ClearNote || t.Confirm {
		return false
	}
	// 登记号可超过有符号整型范围。
	if !decimalRegistration(t.SourceKey) {
		return false
	}
	for _, s := range []string{t.ObjectId, t.SourceVersion, t.RevisionId, t.ExpectedVersion} {
		if _, err := per.RecordID(s); err != nil || s[0] == '0' {
			return false
		}
	}
	return t.RevisionNo == "1"
}

// decimalRegistration 只接受系统给出的无前导零十进制登记号。
func decimalRegistration(s string) bool {
	if len(s) == 0 || len(s) > 39 || s[0] == '0' {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// validPageInput 读取不能夹带修改，新建不能指定登记号。
func validPageInput(q *api.EntryPageDraftRequest, action string) bool {
	if q == nil || action != "CREATE" && !validPageTarget(q.Target) {
		return false
	}
	if action == "READ" {
		return q.RequestId == "" && q.Content == nil
	}
	return (action == "SAVE" || action == "CREATE" && q.Target == nil) && validKey(q.RequestId) && validPageContent(q.Content)
}

// EntryPageDraft 读取也在本事务内持久化资料查看凭据。
func (s SelfAccess) EntryPageDraft(ctx context.Context, q *api.EntryPageDraftRequest, action string, repo data.SecretRepo) (*api.EntryPageDraftReply, error) {
	if !validPageInput(q, action) {
		return nil, roles.ErrInvalid
	}
	mode, store := personnelCommand, q.GetTarget().GetObjectId()
	if action == "CREATE" {
		store = q.Content.Terms.Store
	}
	if action == "READ" {
		mode = personnelWrite
	}
	// 每次重试按最新绑定及实际账套重新装载。
	return personnelWork(ctx, s, mode, func(w *workSession) (*api.EntryPageDraftReply, error) {
		m, err := w.pageSession(s, store)
		if err != nil {
			return nil, err
		}
		repo.Session = w.Actor
		m.materials = repo
		return m.runPage(s, q, action)
	})
}

// runPage 只有新建由服务端生成登记号，保存和回读取原单。
func (m *pageDraft) runPage(s SelfAccess, q *api.EntryPageDraftRequest, action string) (*api.EntryPageDraftReply, error) {
	if action == "CREATE" {
		m.key = s.entryNumber("PAGE/" + q.RequestId)
		m.company = q.Content.Terms.Company
	}
	if action == "READ" {
		return m.readPage(q.Target)
	}
	return m.writePage(q, action)
}

// pageSession 只接受有权门店以及当前经办人。
func (w *workSession) pageSession(s SelfAccess, store string) (*pageDraft, error) {
	e, err := w.prepareEntry(s, store)
	if err != nil {
		return nil, err
	}
	id, err := parseStore(store)
	return &pageDraft{entrySession: e, org: id}, err
}

// loadPage 从授权门店和本企业的当前修订还原原单，来源号不可串换。
func (m *pageDraft) loadPage(id string) error {
	if err := m.pageOwner(id); err != nil {
		return err
	}
	// 先锁原单和修订，再读办理稿。
	if err := checkPersonnelLock(data.LockPERDraft(m.ctx, m.Tx, m.row)); err != nil {
		return err
	}
	return m.loadPageDoc()
}

// pageOwner 在发单预查、保存和读取中核对同一绑定及来源。
func (m *pageDraft) pageOwner(id string) error {
	n, err := per.RecordID(id)
	if err != nil {
		return roles.ErrInvalid
	}
	a := m.Actor
	m.row, err = m.Tx.HcmRevision.Query().Where(r.TenantID(int64(a.TenantID)), r.BookID(a.BookID), r.ID(n), r.SubjectKey(m.store),
		r.FormKey("entry"), r.OwnerMemberID(int64(m.owner.MemberID)), r.OwnerBindingID(m.owner.BindingID)).Only(m.ctx)
	if ent.IsNotFound(err) {
		return roles.ErrForbidden
	}
	return err
}

// loadPageDoc 已发起单和非本次经办均不能复用为草稿。
func (m *pageDraft) loadPageDoc() error {
	row := m.row
	doc, err := m.Tx.HcmPerDocket.Query().Where(d.TenantID(row.TenantID), d.BookID(row.BookID), d.CaseID(row.CaseID), d.RevisionID(row.ID),
		d.Kind("ENTRY"), d.OrgID(int64(m.org)), d.OwnerMember(row.OwnerMemberID), d.OwnerBindingID(row.OwnerBindingID)).Only(m.ctx)
	if ent.IsNotFound(err) {
		return roles.ErrForbidden
	}
	if err != nil {
		return err
	}
	m.company, m.doc = doc.CompanyKey, doc
	return nil
}

// pageRef 只存不可逆的引用，所有工资与姓名留在密文中。
type pageRef struct {
	Rehire  string `json:"rehire,omitempty"`   // 一经选择不得跨人换稿
	Key     string `json:"pageNumber"`         // 暂存登记号
	Content int64  `json:"pageContent,string"` // 本版资料
}

// active 即使知道登记号也不得跨原单、已发或已作废后改稿。
func (m *pageDraft) active(t *api.PersonnelDraftRequest) (pageRef, error) {
	var ref pageRef
	if m.row.ApprovalState != "DRAFT" || m.doc.Stage != "DRAFT" || m.doc.WriterRef != nil || json.Unmarshal(m.doc.Form, &ref) != nil || ref.Content <= 0 {
		return ref, roles.ErrConflict
	}
	if t != nil && (t.SourceVersion != fmt.Sprint(m.row.CaseID) || t.SourceKey != ref.Key) {
		return ref, roles.ErrConflict
	}
	if m.doc.SubjectKey != EntrySubject(m.doc.TenantID, ref.Key) {
		return ref, roles.ErrConflict
	}
	m.key = ref.Key
	return ref, nil
}

// readPage 旧版页面按同一修订回读最新内容。
func (m *pageDraft) readPage(t *api.PersonnelDraftRequest) (*api.EntryPageDraftReply, error) {
	if err := m.loadPage(t.RevisionId); err != nil {
		return nil, err
	}
	if err := m.loadMatrix(); err != nil {
		return nil, err
	}
	return m.latestPage(t, false)
}

// latestPage 查看及冲突提示按当前列权裁剪。
func (m *pageDraft) latestPage(t *api.PersonnelDraftRequest, conflict bool) (*api.EntryPageDraftReply, error) {
	ref, err := m.active(t)
	if err != nil {
		return nil, err
	}
	v, err := m.openPage(ref)
	if err != nil {
		return nil, err
	}
	if err = m.pageFields(v, false); err != nil {
		return nil, err
	}
	// 版本冲突只返回已裁剪的当前视图。
	out := m.pageReply(v, m.row.Version)
	if conflict {
		out.Message = "草稿已更新，请重新核对"
	}
	return out, nil
}

// openPage 取本企业本单的密文，正文只在已授权的事务中使用。
func (m *pageDraft) openPage(ref pageRef) (*api.EntryPageContent, error) {
	raw, err := m.materials.DraftContent(m.ctx, m.Tx, m.doc, ref.Content)
	if err != nil {
		return nil, err
	}
	defer clear(raw)
	v := &api.EntryPageContent{}
	if json.Unmarshal(raw, v) != nil || v.GetTerms().GetStore() != m.store || v.Terms.Company != m.company {
		return nil, roles.ErrConflict
	}
	return v, nil
}

// pageReply 定位可直接传给发起和删除动作。
func (m *pageDraft) pageReply(v *api.EntryPageContent, version int64) *api.EntryPageDraftReply {
	row := m.row
	t := &api.PersonnelDraftRequest{Origin: "PAGE", ObjectId: m.store, SourceKey: m.key, SourceVersion: fmt.Sprint(row.CaseID),
		RevisionId: fmt.Sprint(row.ID), RevisionNo: fmt.Sprint(row.RevisionNo), ExpectedVersion: strconv.FormatInt(version, 10)}
	return &api.EntryPageDraftReply{CaseId: t.SourceVersion, Registration: m.key, Target: t, Content: v, Editable: pageEditable(m.matrix)}
}

// profileMaterialPending 资料暂存与被退回的正式审批不能混用。
func profileMaterialPending(row *ent.HcmRevision, d *ent.HcmPerDocket) bool {
	return d.Stage == "DRAFT" && row.ApprovalState == "DRAFT" && d.PersonID != nil && row.SubjectKey != nil && *row.SubjectKey == d.SubjectKey && d.OwnerBindingID == row.OwnerBindingID
}
