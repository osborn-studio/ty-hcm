// 转正、晋级与调薪申请从批准来源取得目标，沿用独立固定流程。
package directory

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"

	"time"
	// 统一流程和受控业务来源。
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// CreateTerm 创建一张异动申请，不从请求取得原值或审核人。
func (w Workflow) CreateTerm(ctx context.Context, in *api.PersonnelTermRequest) (*api.PersonnelApprovalReceipt, error) {
	if in.GetAxis() == "RESOLUTION" || in.GetAxis() == "EXIT" || in.GetAxis() == "TRANSFER" || in.GetAxis() == "RELATION" || additionalAssignment(in.GetAxis()) {
		return nil, ErrInvalid
	}
	return w.createPersonnelTerm(ctx, in)
}

// createPersonnelTerm 对照当前权限及受控版本创建修订。
func (w Workflow) createPersonnelTerm(ctx context.Context, in *api.PersonnelTermRequest) (*api.PersonnelApprovalReceipt, error) {
	var out *api.PersonnelApprovalReceipt
	err := w.runTermSource(ctx, in, func(x *workSession) error {
		t, err := x.termTicket(in)
		if err != nil {
			return err
		}
		// 必须在本次事务中完成登记。
		out, err = t.requestTerm(in)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// termTicket 先判定独立权限，再访问受控来源，防止用无权申请探测他人雇佣。
func (x *workSession) termTicket(in *api.PersonnelTermRequest) (*approvalTicket, error) {
	if !validTermRequest(in) {
		return nil, ErrInvalid
	}
	store := x.entryStore(in.ObjectId)
	if x.me == nil || store == "" {
		return nil, ErrForbidden
	}
	// 未获权时绝不向请求人确认来源是否存在。
	t := &approvalTicket{ticket: &ticket{workSession: x}}
	t.body.entryPayload = entryPayload{Owner: x.me.Person, Store: store, Object: in.ObjectId, Key: in.SourceKey, Version: in.SourceVersion,
		Term: &perstore.TermProof{Axis: in.Axis}, Data: &api.PersonnelDraftData{ArrivalDate: &in.EffectiveOn}}
	if !t.permit(x.me, "entry", "submit", "DRAFT") {
		return nil, ErrForbidden
	}
	return t, nil
}

// validTermRequest 客户端只能指定合法的异动轴、精确版本和公历日。
func validTermRequest(in *api.PersonnelTermRequest) bool {
	if in == nil || termAction(in.Axis) == "" || !validKey(in.RequestId) || !per.TermReference(in.SourceKey) {
		return false
	}
	v, err := per.RecordID(in.SourceVersion)
	if err != nil || fmt.Sprint(v) != in.SourceVersion {
		return false
	}
	_, err = per.BusinessPeriod(in.EffectiveOn, in.EffectiveOn)
	return err == nil
}

// requestTerm 同请求号在原身份下只回读原受理。
func (t *approvalTicket) requestTerm(in *api.PersonnelTermRequest) (*api.PersonnelApprovalReceipt, error) {
	req := t.request("PER_TERM_CREATE", in.RequestId, "source:"+orgDigest(in.SourceKey, in.SourceVersion), in)
	req.ActionCode = "PER_TERM_CREATE"
	req.ActorKey = t.personnelActor(t.me.BindingID)
	old, err := t.prior(req)
	if err != nil {
		return nil, err
	}
	if old != nil {
		return t.termReplay(old.ResultRef)
	}
	// 重放不再重复登记来源。
	change, err := t.loadTerm()
	if err != nil {
		return nil, err
	}
	t.bindChange(change)
	if additionalAssignment(change.proof.Axis) && !t.permit(t.me, "entry", "submit", "DRAFT") {
		return nil, ErrForbidden
	}
	return t.insertTerm(req, change.originalCase)
}

// bindChange 只在已核准实际主职上办理。
func (t *approvalTicket) bindChange(change *termChange) {
	p := &t.body.entryPayload
	p.Segment, p.Digest, p.Term = change.segment.SegmentNo, change.digest, &change.proof
	p.Data.EmployerKey = &change.proof.Company
	p.bindTransfer(change)
	p.Handover = change.proof.Axis == "TRANSFER" && !t.permit(t.me, "entry", "submit", "DRAFT")
}

// termReplay 旧请求不能切换申请或可见身份。
func (t *approvalTicket) termReplay(ref string) (*api.PersonnelApprovalReceipt, error) {
	id, err := per.RecordID(ref)
	if err != nil {
		return nil, ErrConflict
	}
	rows, err := t.approvalTickets(id)
	if err != nil {
		return nil, err
	}
	// 同一受理号也要与当前账号及原来源一致。
	if len(rows) != 1 || rows[0].body.Term == nil || rows[0].Value.Owner != workActor(t.me) || rows[0].body.Key != t.body.Key {
		return nil, ErrForbidden
	}
	// 单店草稿只能重放脱敏交接回执，其余修订必须仍获双方授权。
	current := rows[0]
	if !current.body.Handover && !current.permit(t.me, "entry", "submit", "DRAFT") {
		return nil, ErrForbidden
	}
	// 合拆未送审草稿按当前原件重新核对，已冻结修订仍只重放。
	if current.body.Pair != nil {
		return current.replayPairDraft()
	}
	return current.receipt(), nil
}

// insertTerm 申请、首修订和受理记录由同一事务提交。
func (t *approvalTicket) insertTerm(req flow.Request, original *int64) (*api.PersonnelApprovalReceipt, error) {
	if err := t.createTermDraft(original); err != nil {
		return nil, err
	}
	return t.firstTerm(req)
}

// createTermDraft 草稿和首修订同事务建立，替代只随实际提交登记命令。
func (t *approvalTicket) createTermDraft(original *int64) error {
	p, a := t.body.entryPayload, t.Actor
	raw, err := json.Marshal(p)
	if err != nil {
		return err
	}
	// 主单号和公司来自当前受理。
	t.record, err = t.Tx.HcmCase.Create().SetTenantID(int64(a.TenantID)).SetBookID(a.BookID).SetBusinessCode("PER").
		SetObjectKey(rand.Text()).SetCompanyKey(p.Term.Company).SetNillableCorrectionOfID(original).Save(t.ctx)
	if err != nil {
		return err
	}
	// 固定异动表单，与有材料的入职草稿隔离。
	t.row, err = t.Tx.HcmRevision.Create().SetTenantID(int64(a.TenantID)).SetBookID(a.BookID).SetCaseID(t.record.ID).
		SetRevisionNo(1).SetOwnerMemberID(int64(a.MembershipID)).SetOwnerBindingID(t.me.BindingID).SetFormKey(p.form()).SetFormVersion("1").
		SetSubjectKey(p.Store).SetPayload(raw).SetApprovalState("DRAFT").Save(t.ctx)
	return err
}

// firstTerm 回读修订后再记录首个受理事件。
func (t *approvalTicket) firstTerm(req flow.Request) (*api.PersonnelApprovalReceipt, error) {
	if !t.decode() {
		return nil, ErrConflict
	}
	return t.recordTerm(req)
}

// recordTerm 事件不包含待遇内容。
func (t *approvalTicket) recordTerm(req flow.Request) (*api.PersonnelApprovalReceipt, error) {
	cmd, err := t.workSession.record(req, fmt.Sprint(t.record.ID), "COMPLETED")
	if err != nil {
		return nil, err
	}
	if err = t.registerPair(cmd); err != nil {
		return nil, err
	}
	_, err = t.log(cmd, caseRef(t.record.ID), workLog{Revision: t.Value.Number, After: 1, Receipt: "DRAFT"})
	return t.receipt(), err
}

// termLookup 业务日仅按日期解析，不依赖本机时区。
func (t *approvalTicket) termLookup() (perstore.Lookup, error) {
	p := t.body
	day, err := time.Parse(time.DateOnly, p.Data.GetArrivalDate())
	version, ve := per.RecordID(p.Version)
	if err != nil || ve != nil {
		return perstore.Lookup{}, roles.ErrInvalid
	}
	return perstore.Lookup{Tenant: int64(t.Actor.TenantID), Book: t.Actor.BookID, Store: p.Store, Key: p.Key, Version: version, Day: day}, nil
}

// runTermSource 原单形成前只从受控来源取账号和雇佣键，没有来源的请求仍先验权。
func (w Workflow) runTermSource(ctx context.Context, in *api.PersonnelTermRequest, fn func(*workSession) error) error {
	if !validTermRequest(in) {
		return ErrInvalid
	}
	// 与停用入口共用只读动作核对，避免关联账号查键先读取无权来源。写入时仍在企业锁内重新核权。
	if err := w.LegacyTermAccess(ctx, in, nil); err != nil {
		return err
	}
	version, err := per.RecordID(in.SourceVersion)
	if err != nil {
		return ErrInvalid
	}
	source := data.PERTermSource{Key: perstore.TermPolicyKey(in.Axis, in.SourceKey), Version: version}
	return w.runPERScope(ctx, &data.PERApprovalScope{Source: source}, true, fn)
}
