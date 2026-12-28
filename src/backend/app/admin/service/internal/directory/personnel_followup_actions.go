// 交接事项的追加更正、说明和人工核对在锁内复用既有仓储与状态机。
package directory

import (
	"crypto/sha256"
	"fmt"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	deliver "go-wind-admin/app/admin/service/internal/data/ent/hcmperdelivery"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// correct 先核已完成及最新前件，再由 RegisterFollowups 追加唯一下一版。
func (v *followupWork) correct(in followupInput, msg *api.PersonnelFollowupCorrect) (*api.PersonnelFollowupReceipt, error) {
	req := v.request("PER_FOLLOWUP_CORRECT", in.request, in.followup, in.edition, in.version, msg.GetCorrectionKey(), msg.GetProofRef(), msg.GetDifferenceRef())
	cmd, old, err := v.begin(req)
	if err != nil {
		return nil, err
	}
	// 重放只回原结果，新受理才核对现行版本与既有判定。
	if old != nil {
		return v.receipt(old)
	}
	if err = v.correctGuard(in, msg); err != nil {
		return nil, err
	}
	next, err := v.registerCorrection(cmd, msg)
	if err != nil {
		return nil, err
	}
	if err = v.finishCommand(cmd, next, v.row.Version, "PER_FOLLOWUP_CORRECT"); err != nil {
		return nil, err
	}
	return v.receipt(next)
}

// correctGuard 核对页面版本和既有判定层的办结及前件链条件。
func (v *followupWork) correctGuard(in followupInput, msg *api.PersonnelFollowupCorrect) error {
	edition, version := in.editionNo(), in.versionNo()
	if v.row.Edition != edition || v.row.Version != version {
		return ErrConflict
	}
	edit := perstore.FollowupEdit{SourceItem: v.row.ItemKey, Expected: followupRef(v.row), Actor: workActor(v.t.me),
		Authorized: true, Action: "CORRECT", Key: msg.GetCorrectionKey(), Proof: msg.GetProofRef()}
	dec, err := perstore.DecideExitFollowup(v.facts(), edit)
	if err != nil || dec.Action != "APPEND" {
		return ErrConflict
	}
	return nil
}

// registerCorrection 以原事项来源登记下一版，人工项立即完成并保留只读前件。
func (v *followupWork) registerCorrection(cmd *ent.HcmCommand, in *api.PersonnelFollowupCorrect) (*ent.HcmPerFollowup, error) {
	q, err := v.correctionRequest(cmd, in)
	if err != nil {
		return nil, err
	}
	ids, err := data.RegisterFollowups(v.t.ctx, v.t.Tx, q)
	if err != nil {
		return nil, entryEditError(err)
	}
	// 同日同前件只允许追加一笔新版本。
	if len(ids) != 1 || ids[0] == v.row.ID {
		return nil, ErrConflict
	}
	next, err := v.t.Tx.HcmPerFollowup.Get(v.t.ctx, ids[0])
	if err != nil {
		return nil, err
	}
	return v.settleManual(cmd, next, q.Proof)
}

// settleManual 无下游的人工更正即最新核实结论，仍保持可追加下一版。
func (v *followupWork) settleManual(cmd *ent.HcmCommand, next *ent.HcmPerFollowup, proof string) (*ent.HcmPerFollowup, error) {
	if next.Routing != "MANUAL" || next.Status != "PENDING" {
		return next, nil
	}
	v.actor.Command = cmd.ID
	closed, err := data.CloseFollowup(v.t.ctx, v.t.Tx, data.FollowupClose{Tenant: next.TenantID, Book: next.BookID, Followup: next.ID,
		Actor: v.actor, Proof: proof, Edition: next.Edition, Version: next.Version, At: v.t.Now})
	if err != nil {
		return nil, entryEditError(err)
	}
	return closed, nil
}

// correctionRequest 从锁内事项还原稳定来源、责任人和原有去向，禁止客户端自报。
func (v *followupWork) correctionRequest(cmd *ent.HcmCommand, in *api.PersonnelFollowupCorrect) (data.FollowupRequest, error) {
	span, err := v.followupSpan()
	if err != nil {
		return data.FollowupRequest{}, err
	}
	// 来源为人工时不得夹带下游差异，已有投递时必须提供已核差异。
	target, err := v.followupTarget()
	if err != nil {
		return data.FollowupRequest{}, err
	}
	if (target == "") != (in.GetDifferenceRef() == "") {
		return data.FollowupRequest{}, ErrConflict
	}
	v.actor.Command = cmd.ID
	q := data.FollowupRequest{Source: perstore.FollowupSource{TenantID: v.row.TenantID, Episode: v.row.EpisodeKey, Kind: v.row.Kind, Origin: v.row.OriginLineKey},
		BookID: v.row.BookID, CaseID: v.row.CaseID, RevisionID: v.row.RevisionID, Company: v.row.CompanyKey, Subject: v.row.SubjectKey,
		EmploymentID: followupID(v.row.EmploymentID), ArrivalID: followupID(v.row.ArrivalID), OwnerMember: v.owner.Member,
		OwnerBinding: v.owner.Binding, OwnerKey: v.owner.Key,
		Period: span, Zone: v.t.team.Book.TimeZone, Proof: in.GetProofRef(), Target: target, Actor: v.actor, At: v.t.Now}
	// 更正必须指向锁内现行版次和并发版本。
	q.Change = &data.FollowupChange{Prior: v.row.ID, Edition: v.row.Edition, Version: v.row.Version,
		Key: in.GetCorrectionKey(), Difference: in.GetDifferenceRef()}
	return q, nil
}

// followupSpan 日期事项还原当地半开区间，无期间项保持零值。
func (v *followupWork) followupSpan() (orgfacts.Period, error) {
	if v.row.FromDay == nil {
		return orgfacts.Period{}, nil
	}
	if v.row.UntilDay == nil {
		return orgfacts.Period{}, ErrConflict
	}
	return orgfacts.Period{From: v.row.FromDay.Format(time.DateOnly), Until: v.row.UntilDay.Format(time.DateOnly)}, nil
}

// followupTarget 只有原事项已有下游投递时沿用原受控接收方。
func (v *followupWork) followupTarget() (string, error) {
	if v.row.Routing == "MANUAL" {
		return "", nil
	}
	d, err := v.delivery()
	if err != nil {
		return "", err
	}
	return d.TargetRef, nil
}

// delivery 定位本事项的逐日投递，缺失即不可新增或核对外部状态。
func (v *followupWork) delivery() (*ent.HcmPerDelivery, error) {
	d, err := v.x.Tx.HcmPerDelivery.Query().Where(deliver.TenantID(v.row.TenantID), deliver.BookID(v.row.BookID), deliver.Kind("HANDOFF"), deliver.FollowupID(v.row.ID)).ForUpdate().Only(v.t.ctx)
	if ent.IsNotFound(err) {
		return nil, ErrConflict
	}
	return d, err
}

// note 只追加说明证据，原事项版本、状态和下游投递保持不变。
func (v *followupWork) note(in followupInput, key, proof string) (*api.PersonnelFollowupReceipt, error) {
	req := v.request("PER_FOLLOWUP_NOTE", in.request, in.followup, in.edition, in.version, key, proof)
	cmd, old, err := v.begin(req)
	if err != nil || old != nil {
		// 重放只回原说明，新受理才核对现行事项。
		return v.replayed(old, err)
	}
	// 说明只挂在尚未被替代的现行事项，不改变原结论。
	edition, version := in.editionNo(), in.versionNo()
	if v.row.Edition != edition || v.row.Version != version || v.row.SupersededAt != nil {
		return nil, ErrConflict
	}
	v.actor.Command = cmd.ID
	if err = data.AddFollowupNote(v.t.ctx, v.t.Tx, data.FollowupNote{Tenant: v.row.TenantID, Book: v.row.BookID, Followup: v.row.ID,
		Actor: v.actor, Key: key, Proof: proof}); err != nil {
		return nil, entryEditError(err)
	}
	if err = v.finishCommand(cmd, v.row, v.row.Version, "PER_FOLLOWUP_NOTE"); err != nil {
		return nil, err
	}
	return v.receipt(v.row)
}

// manual 把无外部系统时的投递转人工核对，不发送、不查询对方。
func (v *followupWork) manual(in followupInput, proof string) (*api.PersonnelFollowupDeliveryReceipt, error) {
	req := v.request("PER_DELIVERY_MANUAL", in.request, in.followup, in.version, proof)
	cmd, old, err := v.begin(req)
	if err != nil || old != nil {
		// 重放只回本地投递状态，不重复登记人工核对。
		return v.replayedDelivery(old, err)
	}
	if err = v.deliveryGuard(in); err != nil {
		return nil, err
	}
	// 人工核对只更新本地状态并登记同事务命令。
	before := v.row.Version
	v.actor.Command = cmd.ID
	res, err := v.markManual(in, proof)
	if err != nil {
		return nil, err
	}
	if err = v.finishCommand(cmd, v.row, before, "PER_DELIVERY_MANUAL"); err != nil {
		return nil, err
	}
	return v.deliveryReceipt(v.row, res.Action)
}

// markManual 只登记本地人工核对依据并释放租约，不发起外部动作。
func (v *followupWork) markManual(in followupInput, proof string) (data.DeliveryResult, error) {
	q := data.ManualDeliveryCheck{DeliveryID: data.DeliveryID{Tenant: v.row.TenantID, Book: v.row.BookID, Followup: v.row.ID},
		Actor: v.actor, Key: manualKey("manual", in.request, v.row.ID), Proof: proof, At: v.t.Now}
	res, err := data.MarkDeliveryManual(v.t.ctx, v.t.Tx, q)
	return res, entryEditError(err)
}

// replayed 统一区分首次受理错误与同请求重放回读，避免空命令继续执行。
func (v *followupWork) replayed(old *ent.HcmPerFollowup, err error) (*api.PersonnelFollowupReceipt, error) {
	if err != nil {
		return nil, err
	}
	return v.receipt(old)
}

// replayedDelivery 同请求重放只回本地投递状态。
func (v *followupWork) replayedDelivery(old *ent.HcmPerFollowup, err error) (*api.PersonnelFollowupDeliveryReceipt, error) {
	if err != nil {
		return nil, err
	}
	return v.deliveryReceipt(v.row, "REPLAY")
}

// deliveryGuard 只允许现行、有下游投递的事项进入人工核对，原版本必须一致。
func (v *followupWork) deliveryGuard(in followupInput) error {
	version := in.versionNo()
	if v.row.Routing == "MANUAL" || v.row.Version != version {
		return ErrConflict
	}
	_, err := v.delivery()
	return err
}

// result 登记人工核对结论；终态回执只在已有真实尝试时按既有规则确认。
func (v *followupWork) result(in followupInput, msg *api.PersonnelFollowupDeliveryResult) (*api.PersonnelFollowupDeliveryReceipt, error) {
	req := v.request("PER_DELIVERY_RESULT", in.request, in.followup, in.version, msg.GetResult(), msg.GetReceiptKey(), msg.GetReceiptRef(), msg.GetProofRef())
	cmd, old, err := v.begin(req)
	if err != nil || old != nil {
		// 重放只回本地投递状态，不重复登记人工结果。
		return v.replayedDelivery(old, err)
	}
	if err = v.deliveryGuard(in); err != nil {
		return nil, err
	}
	before := v.row.Version
	v.actor.Command = cmd.ID
	// 人工核对结果只按本地状态机登记，不替代任何外部发送。
	res, err := v.recordDeliveryResult(in, msg)
	if err != nil {
		return nil, err
	}
	if err = v.finishCommand(cmd, v.row, before, "PER_DELIVERY_RESULT"); err != nil {
		return nil, err
	}
	return v.deliveryReceipt(v.row, res.Action)
}

// recordDeliveryResult 按既有确认规则回写已核回执，或无外部结果时只记人工依据。
func (v *followupWork) recordDeliveryResult(in followupInput, msg *api.PersonnelFollowupDeliveryResult) (data.DeliveryResult, error) {
	q := data.ManualDeliveryResult{DeliveryID: data.DeliveryID{Tenant: v.row.TenantID, Book: v.row.BookID, Followup: v.row.ID},
		Actor: v.actor, Key: manualKey("result", in.request, v.row.ID), Proof: msg.GetProofRef(), Result: msg.GetResult(),
		ReceiptKey: msg.GetReceiptKey(), ReceiptRef: msg.GetReceiptRef(), At: v.t.Now}
	res, err := data.RecordManualDeliveryResult(v.t.ctx, v.t.Tx, q)
	return res, entryEditError(err)
}

// manualKey 生成受控不可变的人工核对登记键，不写入请求原文。
func manualKey(scope, request string, id int64) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%s\x00%d", scope, request, id)))
	return fmt.Sprintf("%x", sum)
}

// deliveryReceipt 只读取本地投递状态，不声称外部接收。
func (v *followupWork) deliveryReceipt(row *ent.HcmPerFollowup, action string) (*api.PersonnelFollowupDeliveryReceipt, error) {
	if row.Routing == "MANUAL" {
		return nil, ErrConflict
	}
	d, err := v.x.Tx.HcmPerDelivery.Query().Where(deliver.TenantID(row.TenantID), deliver.BookID(row.BookID), deliver.Kind("HANDOFF"), deliver.FollowupID(row.ID)).Only(v.t.ctx)
	if err != nil {
		return nil, err
	}
	return &api.PersonnelFollowupDeliveryReceipt{FollowupId: fmt.Sprint(row.ID), DeliveryId: fmt.Sprint(d.ID), State: d.State,
		Version: fmt.Sprint(d.Version), Attempt: fmt.Sprint(d.Attempt), Action: action}, nil
}
