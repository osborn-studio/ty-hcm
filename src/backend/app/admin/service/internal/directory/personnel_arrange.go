// 发单后的用工安排在原单审批锁内重新核权、核准、密封并记录审计。
package directory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ErrEntryCompanyChange 既有单据不迁移登记范围和密文用途。
var ErrEntryCompanyChange = errors.New("换公司请取消本单后重新发起")

// arrangementChange 仅包含本次授权事务的受理信息。
type arrangementChange struct {
	target VerifyTarget                // 页面版本
	input  *api.EntryArrangementChange // 当前选择
	store  data.SecretRepo             // 原企业密封服务
	access SelfAccess                  // 选账身份
}

// ChangeArrangement 沿用人员命令、锁和当前经办授权。
func (w Workflow) ChangeArrangement(ctx context.Context, q *api.EntryArrangementChange) (*api.EntryArrangementResult, error) {
	target, err := ParseVerifyTarget(q.GetTarget())
	if err != nil || !validKey(q.RequestId) || !validDirectTerms(q.Terms) {
		return nil, ErrInvalid
	}
	c := arrangementChange{target: target, input: q, store: w.ProfileStore, access: SelfAccess{Store: w.Editor.Access, User: w.User}}
	var out *api.EntryArrangementResult
	// 按原单锁定账号、主体和企业后才读写原件。
	err = w.runPERScope(ctx, &data.PERApprovalScope{Case: target.Case}, true, func(x *workSession) error {
		out, err = c.locked(x)
		return entryEditError(err)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// locked 用单据定位唯一当前修订。
func (c arrangementChange) locked(x *workSession) (*api.EntryArrangementResult, error) {
	rows, err := x.approvalTickets(c.target.Case)
	if err != nil {
		return nil, err
	}
	if len(rows) != 1 {
		return nil, ErrForbidden
	}
	return c.apply(rows[0])
}

// apply 同号回查必须仍持有原单办理权限。
func (c arrangementChange) apply(t *approvalTicket) (*api.EntryArrangementResult, error) {
	if t.owners == nil || t.body.Issued == nil || !t.currentOwner() || !t.permit(t.me, "entry", "submit", "DRAFT") {
		return nil, ErrForbidden
	}
	d := t.owners.docket
	if d.Kind != "ENTRY" || !t.matchesDocket(d) || d.RootCaseID != d.CaseID {
		return nil, ErrConflict
	}
	e, err := c.authorized(t)
	if err != nil {
		return nil, err
	}
	return c.accept(t, e)
}

// accept 先识别同一次提交，后校验旧页面版本。
func (c arrangementChange) accept(t *approvalTicket, e *entrySession) (*api.EntryArrangementResult, error) {
	d := t.owners.docket
	req, err := c.request(t)
	if err != nil {
		return nil, err
	}
	prior, err := t.prior(req)
	if err != nil {
		return nil, err
	}
	// 已受理请求无需重放密文写入。
	if prior != nil {
		return arrangementReceipt(d), nil
	}
	if t.row.ApprovalState != "DRAFT" || c.target != (VerifyTarget{Case: d.CaseID, Revision: d.RevisionID, Version: d.Version, Epoch: d.FillEpoch}) {
		return nil, ErrConflict
	}
	return c.change(t, e, req)
}

// authorized 旧范围与目标门店分别核验，不能靠改门店取得原单。
func (c arrangementChange) authorized(t *approvalTicket) (*entrySession, error) {
	d, terms := t.owners.docket, c.input.Terms
	e, err := t.prepareEntry(c.access, fmt.Sprint(d.OrgID))
	if err != nil {
		return nil, err
	}
	e.company = d.CompanyKey
	if err = e.allowArrangement(); err != nil {
		return nil, err
	}
	// 先核原单办理权限，再提示不可换公司。
	if terms.Company != d.CompanyKey {
		return nil, ErrEntryCompanyChange
	}
	if terms.Store == e.store {
		return e, nil
	}
	return c.destination(t)
}

// destination 另一门店必须也可独立办理。
func (c arrangementChange) destination(t *approvalTicket) (*entrySession, error) {
	e, err := t.prepareEntry(c.access, c.input.Terms.Store)
	if err != nil {
		return nil, err
	}
	e.company = c.input.Terms.Company
	return e, e.allowArrangement()
}

// allowArrangement 整份安排写入不能夹带无权字段。
func (e *entrySession) allowArrangement() error {
	m, err := e.arrangementMatrix()
	if err != nil {
		return err
	}
	return writableArrangement(m)
}

// writableArrangement 编辑和回读使用同一组必需权限。
func writableArrangement(m per.FieldMatrix) error {
	for _, key := range []string{"company", "store", "position", "department", "date", "supervisor", "relation", "payGroup", "salary", "exemptReason"} {
		if !m.Allows("arrange", key, true) {
			return ErrForbidden
		}
	}
	return nil
}

// request 含金额的正文只参与企业密钥签名。
func (c arrangementChange) request(t *approvalTicket) (flow.Request, error) {
	raw, err := json.Marshal(c.input)
	if err != nil {
		return flow.Request{}, err
	}
	defer clear(raw)
	digest, err := c.store.Keys.EntryIntent(int64(t.Actor.TenantID), raw)
	if err != nil {
		return flow.Request{}, err
	}
	return flow.Request{TenantID: t.Actor.TenantID, BookID: t.Actor.BookID, ActorKey: t.personnelActor(t.me.BindingID), ActionCode: "PER_ENTRY_ARRANGE",
		ObjectKey: caseRef(t.record.ID), RequestKey: c.input.RequestId, Digest: digest}, nil
}

// change 发单与修改共用岗位、上级、试用期、工资和免占规则。
func (c arrangementChange) change(t *approvalTicket, e *entrySession, req flow.Request) (*api.EntryArrangementResult, error) {
	raw := &api.PersonnelIssueRequest{Terms: c.input.Terms}
	draft := entryRecord{body: entryPayload{Data: issueDraftData(raw.Terms)}}
	terms, err := e.issueTerms(raw, draft, t.owners.docket.SubjectKey)
	if err != nil {
		return nil, err
	}
	// 命令、密文和审计都在同一事务内。
	cmd, err := t.recordCommandArrangement(req)
	if err != nil {
		return nil, err
	}
	q := arrangeReview(t, cmd)
	next, err := q.ReplaceOffer(t.ctx, t.Tx, c.store, terms.Offer)
	if err != nil {
		return nil, err
	}
	if err = t.refreshArrangement(next, terms.Offer); err != nil {
		return nil, err
	}
	_, err = t.log(cmd, req.ObjectKey, workLog{Revision: t.row.RevisionNo, Before: t.owners.docket.Version, After: next.Version, Receipt: next.Stage})
	return arrangementReceipt(next), err
}

// recordCommandArrangement 受理回执只引用当前修订。
func (t *approvalTicket) recordCommandArrangement(req flow.Request) (*ent.HcmCommand, error) {
	return t.workSession.record(req, fmt.Sprint(t.row.ID), "COMPLETED")
}

// arrangeReview 复用核验仓储的办理版本和经办人校验。
func arrangeReview(t *approvalTicket, cmd *ent.HcmCommand) data.EntryReviewCommand {
	d := t.owners.docket
	return data.EntryReviewCommand{Tenant: d.TenantID, Book: d.BookID, Member: d.OwnerMember, Binding: d.OwnerBindingID, Actor: t.me.Person, OwnerEpoch: d.OwnerEpoch,
		Target: data.FormTarget{Case: d.CaseID, Revision: d.RevisionID, Version: d.Version, Epoch: d.FillEpoch}, Command: cmd.ID, At: t.Now, Digest: cmd.RequestDigest, Action: "ARRANGE"}
}

// refreshArrangement 新修订重新从办理稿装载安排，旧审批冻结内容和意见不改。
func (t *approvalTicket) refreshArrangement(next *ent.HcmPerDocket, offer per.EntryOffer) error {
	if string(t.row.Payload) == "{}" && next.OrgID == t.owners.docket.OrgID {
		return nil
	}
	// 还原正式发单草稿，由送审重新冻结新引用及岗位资料。
	if t.body.Issued == nil || offer.Company != t.record.CompanyKey {
		return roles.ErrConflict
	}
	return t.Tx.HcmRevision.UpdateOne(t.row).Where(hcmrevision.ApprovalState("DRAFT"), hcmrevision.Version(t.row.Version)).
		SetPayload([]byte("{}")).SetSubjectKey(fmt.Sprint(next.OrgID)).AddVersion(1).SetUpdatedAt(t.Now).Exec(t.ctx)
}

// arrangementReceipt 编号保持十进制文本。
func arrangementReceipt(d *ent.HcmPerDocket) *api.EntryArrangementResult {
	return &api.EntryArrangementResult{Target: &api.EntryVerifyTarget{CaseId: fmt.Sprint(d.CaseID), RevisionId: fmt.Sprint(d.RevisionID),
		Version: fmt.Sprint(d.Version), FillEpoch: fmt.Sprint(d.FillEpoch)}, Stage: d.Stage}
}
