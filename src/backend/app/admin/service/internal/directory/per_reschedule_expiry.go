// 改期证件有效期重核由有权核验的 HR 看过原件后追加证据，不修改原修订核验行。
package directory

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	v "go-wind-admin/app/admin/service/internal/data/ent/hcmperviewlog"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
)

// dateExpiryInput 改期证件重核经原始输入校验后的稳定参数。
type dateExpiryInput struct {
	caseID     int64  // 原入职单
	revisionID int64  // 原单已批修订
	day        string // 重核针对的拟生效日
	conclusion string // CURRENT 或 EXPIRED
	reason     string // 过期仍通过的核实说明
	request    string // 本次重核请求号
}

// dateExpiryWrite 一次重核写命令、说明、证据与审计所需的锁内上下文。
type dateExpiryWrite struct {
	t      *approvalTicket     // 已锁原单
	d      *ent.HcmPerDocket   // 原入职办理稿
	p      dateExpiryInput     // 已校验结论
	photo  per.PhotoRequest    // 当前证件照片版本
	proof  int64               // 本次查看凭据
	access EntryOriginalAccess // 企业资料仓储
}

// RecheckRescheduleExpiry 只追加新日期的有效期结论，不改变原批准和原核验行。
func (w Workflow) RecheckRescheduleExpiry(ctx context.Context, in *api.RescheduleExpiryRequest, access EntryOriginalAccess) (*api.RescheduleExpiryReply, error) {
	p, err := parseDateExpiryInput(in)
	if err != nil {
		return nil, err
	}
	var out *api.RescheduleExpiryReply
	err = w.runPERScope(ctx, &data.PERApprovalScope{Case: p.caseID}, true, func(x *workSession) error {
		rows, err := x.approvalTickets(p.caseID)
		if err != nil || len(rows) != 1 {
			return ErrConflict
		}
		out, err = x.recheckDateExpiry(rows[0], p, access)
		return err
	})
	return out, err
}

// parseDateExpiryInput 编号、日期、结论、说明和请求号都按原文校验。
func parseDateExpiryInput(in *api.RescheduleExpiryRequest) (dateExpiryInput, error) {
	if in == nil {
		return dateExpiryInput{}, ErrInvalid
	}
	p, err := parseDateExpiryTarget(in)
	if err != nil {
		return dateExpiryInput{}, err
	}
	return parseDateExpiryReason(p, in.GetReason())
}

// parseDateExpiryTarget 原单、修订、日期、结论和请求号必须规范有效。
func parseDateExpiryTarget(in *api.RescheduleExpiryRequest) (dateExpiryInput, error) {
	p := dateExpiryInput{day: in.GetDay(), conclusion: in.GetConclusion(), request: in.GetRequestId()}
	var err error
	if p.caseID, err = ParseRecordID(in.GetCaseId()); err != nil || p.caseID <= 0 {
		return dateExpiryInput{}, ErrInvalid
	}
	if p.revisionID, err = ParseRecordID(in.GetRevisionId()); err != nil || p.revisionID <= 0 {
		return dateExpiryInput{}, ErrInvalid
	}
	day, err := time.Parse(time.DateOnly, p.day)
	if err != nil || day.Format(time.DateOnly) != p.day || !validDateExpiryConclusion(p.conclusion) || !validKey(p.request) {
		return dateExpiryInput{}, ErrInvalid
	}
	return p, nil
}

// parseDateExpiryReason 说明按受控文本校验，已过期仍通过必须写明原因。
func parseDateExpiryReason(p dateExpiryInput, raw string) (dateExpiryInput, error) {
	p.reason = strings.TrimSpace(raw)
	if p.reason != "" {
		text, ok := per.ProfileText(p.reason, 500)
		if !ok {
			return dateExpiryInput{}, ErrInvalid
		}
		p.reason = text
	}
	if p.conclusion == "EXPIRED" && p.reason == "" {
		return dateExpiryInput{}, ErrInvalid
	}
	return p, nil
}

// validDateExpiryConclusion 只接受两种已定义结论。
func validDateExpiryConclusion(value string) bool {
	return value == "CURRENT" || value == "EXPIRED"
}

// recheckDateExpiry 锁内复核原批准、权限、重放和原件查看凭据。
func (x *workSession) recheckDateExpiry(t *approvalTicket, p dateExpiryInput, access EntryOriginalAccess) (*api.RescheduleExpiryReply, error) {
	d, err := t.dateExpiryDocket(p)
	if err != nil {
		return nil, err
	}
	// 有权核验的 HR 按身份原件用途独立核权，不要求到岗确认人接手。
	if !t.verifyFieldPermit(t.me, "identity.photo", "original", "VERIFY") {
		return nil, ErrForbidden
	}
	req := t.dateExpiryRequest(p)
	old, err := t.prior(req)
	if err != nil {
		return nil, ErrConflict
	}
	// 同一请求先回读原结论，不重复追加证据。
	if old != nil {
		return x.replayDateExpiry(d, old)
	}
	return x.newDateExpiry(t, d, p, access)
}

// newDateExpiry 新日期必须不同于当前有效日，并回查本次完整展示的证件原件。
func (x *workSession) newDateExpiry(t *approvalTicket, d *ent.HcmPerDocket, p dateExpiryInput, access EntryOriginalAccess) (*api.RescheduleExpiryReply, error) {
	root, err := t.dateRoot()
	if err != nil {
		return nil, err
	}
	// 办理稿保留原批准日，连续改期后只能按未封指令的有效日判同日。
	if root.Instr.EffectiveDay.Format(time.DateOnly) == p.day {
		return nil, ErrInvalid
	}
	photo, err := data.CurrentPhoto(d, per.IDExpiry, p.day, "MANUAL")
	if err != nil {
		return nil, ErrConflict
	}
	// 客户端不传证据引用，服务端按当前用户和原件版本查找查看记录。
	proof, err := x.dateExpiryViewProof(t, access, photo)
	if err != nil {
		return nil, err
	}
	return x.writeDateExpiry(dateExpiryWrite{t: t, d: d, p: p, photo: photo, proof: proof, access: access})
}

// dateExpiryDocket 只接受仍生效的原入职已批修订，不改关联子单。
func (t *approvalTicket) dateExpiryDocket(p dateExpiryInput) (*ent.HcmPerDocket, error) {
	if t.owners == nil {
		return nil, ErrConflict
	}
	d := t.owners.docket
	if d == nil || d.Kind != "ENTRY" || d.CaseID != p.caseID || d.RevisionID != p.revisionID || d.RevisionID != t.row.ID ||
		t.row.ApprovalState != "APPROVED" || !t.matchesDocket(d) {
		return nil, ErrConflict
	}
	return d, nil
}

// dateExpiryRequest 请求号绑定原批准、新日期、结论、说明和实际核验人。
func (t *approvalTicket) dateExpiryRequest(p dateExpiryInput) flow.Request {
	d := t.owners.docket
	return flow.Request{TenantID: t.Actor.TenantID, BookID: d.BookID, ActorKey: t.personnelActor(t.me.BindingID),
		ActionCode: "PER_RESCHEDULE_EXPIRY", ObjectKey: caseRef(d.CaseID), RequestKey: p.request,
		Digest: orgDigest("RESCHEDULE_EXPIRY", p.revisionID, p.day, p.conclusion, p.reason, workActor(t.me))}
}

// dateExpiryViewProof 由服务端查找最近一次完整展示记录并回查当前原件版本。
func (x *workSession) dateExpiryViewProof(t *approvalTicket, access EntryOriginalAccess, photo per.PhotoRequest) (int64, error) {
	d := t.owners.docket
	row, err := x.Tx.HcmPerViewLog.Query().Where(v.TenantID(d.TenantID), v.BookID(d.BookID), v.UserID(int64(t.Actor.UserID)),
		v.BindingID(t.me.BindingID), v.CaseID(d.CaseID), v.RevisionID(d.RevisionID), v.OwnerEpoch(d.OwnerEpoch),
		v.Purpose("VERIFY"), v.Phase("VIEWED"), v.AssetID(photo.Asset), v.SetDigestNotNil()).
		Order(ent.Desc(v.FieldID)).First(x.ctx)
	if err != nil {
		return 0, ErrConflict
	}
	route, err := t.entryVerifyRoute(photo.Asset, photo.Edition)
	if err != nil {
		return 0, err
	}
	// 通过当前登录的核验仓储复核同一企业锁内的展示凭据。
	return access.Proof(x.ctx, x.Tx, per.ViewRequest{Route: route, Asset: photo.Asset, Edition: photo.Edition}, row.ReadKey)
}

// writeDateExpiry 命令、密封说明、证据行和审计事件同事务追加。
func (x *workSession) writeDateExpiry(in dateExpiryWrite) (*api.RescheduleExpiryReply, error) {
	req := in.t.dateExpiryRequest(in.p)
	cmd, err := x.record(req, fmt.Sprint(in.d.RevisionID), "COMPLETED")
	if err != nil {
		return nil, dateConflict(err)
	}
	// 说明按当前命令密封，证据只保存引用。
	reasonRef, err := x.sealDateExpiryReason(in, cmd.ID)
	if err != nil {
		return nil, err
	}
	basis := in.basis(in.proof, reasonRef)
	if _, err = data.AppendDateExpiry(x.ctx, x.Tx, data.DateExpiryAppend{Doc: in.d, Command: cmd.ID, Basis: basis, At: in.t.Now}); err != nil {
		return nil, dateConflict(err)
	}
	// 只追加审计事件，原单版本与核验行都不改。
	receipt := map[string]string{"day": in.p.day, "conclusion": in.p.conclusion}
	if _, err = in.t.log(cmd, caseRef(in.d.CaseID), workLog{Revision: in.t.row.RevisionNo, Before: in.t.row.Version, After: in.t.row.Version, Receipt: receipt}); err != nil {
		return nil, dateConflict(err)
	}
	return &api.RescheduleExpiryReply{CaseId: fmt.Sprint(in.d.CaseID), Day: in.p.day, Conclusion: in.p.conclusion}, nil
}

// sealDateExpiryReason 过期通过或补充说明按当前命令密封，原文不进证据。
func (x *workSession) sealDateExpiryReason(in dateExpiryWrite, command int64) (int64, error) {
	if in.p.reason == "" {
		return 0, nil
	}
	ref, err := data.SealEntryReviewNote(x.ctx, x.Tx, data.EntryReviewNote{Store: in.access.Store, Doc: in.d, Command: command,
		Item: "identity.expiry", Note: in.p.reason})
	if err != nil {
		return 0, dateConflict(err)
	}
	return ref, nil
}

// basis 绑定原批准修订、照片版本、新日期、核验人和查看凭据。
func (in dateExpiryWrite) basis(proof, reasonRef int64) data.DateExpiryBasis {
	return data.DateExpiryBasis{Revision: in.d.RevisionID, Day: in.p.day, Conclusion: in.p.conclusion, ReasonRef: reasonRef,
		PhotoBasis: in.photo.Basis, Asset: in.photo.Asset, Edition: in.photo.Edition, ViewProof: proof,
		Member: int64(in.t.me.MembershipID), Binding: in.t.me.BindingID, Epoch: in.t.Actor.Epoch,
		Actor: workActor(in.t.me).PersonKey, OwnerEpoch: in.d.OwnerEpoch}
}

// replayDateExpiry 同一请求回读原证据中的日期与结论。
func (x *workSession) replayDateExpiry(d *ent.HcmPerDocket, old *ent.HcmCommand) (*api.RescheduleExpiryReply, error) {
	row, err := x.Tx.HcmPerEvidence.Query().Where(e.TenantID(d.TenantID), e.BookID(d.BookID), e.CommandID(old.ID),
		e.EventKey(data.DateExpiryEvent)).First(x.ctx)
	if err != nil {
		return nil, ErrConflict
	}
	var b data.DateExpiryBasis
	if json.Unmarshal(row.Basis, &b) != nil {
		return nil, ErrConflict
	}
	return &api.RescheduleExpiryReply{CaseId: fmt.Sprint(d.CaseID), Day: b.Day, Conclusion: b.Conclusion}, nil
}
