// 归属核实直接选择企业内两份永久档案，不使用纠错来源政策。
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
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// OpenRecordPair 预锁双方实际账号，在统一人事事务内受理或重放。
func (w Workflow) OpenRecordPair(ctx context.Context, in *api.RecordPairRequest) (*api.PersonnelApprovalReceipt, error) {
	if !validPairRequest(in) {
		return nil, ErrInvalid
	}
	var out *api.PersonnelApprovalReceipt
	scope := &data.PERApprovalScope{Pair: [2]string{in.FromNumber, in.ToNumber}}
	err := w.runPERScope(ctx, scope, true, func(x *workSession) error {
		t, err := x.pairTicket(in)
		if err != nil {
			return err
		}
		// 重复请求也在原账号与企业锁内读取。
		out, err = t.openPair(in)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// validPairRequest 撤销必须精确指回批准合并的实际修订，合并不能借用旧修订。
func validPairRequest(in *api.RecordPairRequest) bool {
	if in == nil || !validKey(in.RequestId) || in.FromNumber == in.ToNumber || !per.TermReference(in.FromNumber) || !per.TermReference(in.ToNumber) {
		return false
	}
	if reason, ok := per.ProfileText(in.Reason, 500); !ok || reason != in.Reason {
		return false
	}
	if in.Kind == "MERGE" {
		return in.MergeRevisionId == ""
	}
	id, err := per.RecordID(in.MergeRevisionId)
	return in.Kind == "SPLIT" && err == nil && fmt.Sprint(id) == in.MergeRevisionId
}

// pairTicket 仅凭所选门店先核合拆专权，尚不透露人员是否存在。
func (x *workSession) pairTicket(in *api.RecordPairRequest) (*approvalTicket, error) {
	if x.me == nil {
		return nil, ErrForbidden
	}
	loc, err := time.LoadLocation(x.team.Book.TimeZone)
	if err != nil {
		return nil, ErrConflict
	}
	req := &api.PersonnelTermRequest{Axis: "RESOLUTION", RequestId: in.RequestId, ObjectId: in.ObjectId,
		SourceKey: "pair-" + orgDigest(in.RequestId, x.me.BindingID)[:32], SourceVersion: "1", EffectiveOn: x.Now.In(loc).Format(time.DateOnly)}
	t, err := x.termTicket(req)
	if err != nil {
		return nil, err
	}
	// 核实原因密封另存。修订里只放档案号、方向和不可变原件的索引。
	t.body.Term.Value = in.Kind
	t.body.Term.Resolution = &perstore.ResolutionProof{From: in.FromNumber, To: in.ToNumber, Prior: in.MergeRevisionId, Proof: req.SourceKey}
	t.body.Pair = &recordBasis{}
	t.pairReason = in.Reason
	return t, nil
}

// openPair 受理重试只认原身份和原参数，首次建立冻结的双侧范围。
func (t *approvalTicket) openPair(in *api.RecordPairRequest) (*api.PersonnelApprovalReceipt, error) {
	req := t.request("PER_PAIR_CREATE", in.RequestId, "pair:"+t.body.Key, in)
	req.ActorKey = t.personnelActor(t.me.BindingID)
	req.ActionCode = "PER_PAIR_CREATE"
	old, err := t.prior(req)
	if err != nil {
		return nil, err
	}
	if old != nil {
		return t.termReplay(old.ResultRef)
	}
	// 实际影响由服务器逐条定位，申请人无权提交任职、工号或绑定清单。
	v, err := t.loadTerm()
	if err != nil {
		return nil, err
	}
	t.bindChange(v)
	if !t.permit(t.me, "entry", "submit", "DRAFT") {
		return nil, ErrForbidden
	}
	return t.insertTerm(req, v.originalCase)
}

// replayPairDraft 未送审草稿换卡后刷新系统依据，原修订和请求号保持不变。
func (t *approvalTicket) replayPairDraft() (*api.PersonnelApprovalReceipt, error) {
	if t.row.ApprovalState != "DRAFT" {
		return t.receipt(), nil
	}
	change, err := t.loadTerm()
	if err != nil {
		return nil, err
	}
	if change.digest == t.body.Digest {
		return t.receipt(), nil
	}
	t.bindChange(change)
	return t.savePairDraft()
}

// savePairDraft 以原版本条件更新草稿及登记摘要，避免并发覆盖。
func (t *approvalTicket) savePairDraft() (*api.PersonnelApprovalReceipt, error) {
	raw, err := t.revisionPayload(t.body.entryPayload)
	if err != nil || t.owners == nil {
		return nil, ErrConflict
	}
	// 先按原版本保存新摘要，竞争更新必须整笔回滚。
	row, err := t.Tx.HcmRevision.UpdateOne(t.row).Where(r.Version(t.row.Version)).SetPayload(raw).AddVersion(1).Save(t.ctx)
	if err != nil {
		return nil, err
	}
	// 登记行同步提升版本，后续核看不能沿用旧摘要。
	docket, err := t.Tx.HcmPerDocket.UpdateOne(t.owners.docket).Where(d.Version(t.owners.docket.Version), d.RevisionID(row.ID)).
		SetBasisDigest(t.body.Digest).AddVersion(1).SetUpdatedAt(t.Now).Save(t.ctx)
	if err != nil {
		return nil, err
	}
	t.row, t.owners.docket, t.Value.Version = row, docket, row.Version
	return t.receipt(), nil
}

// registerPair 业务登记、初始经办、受控原因和命令同生共灭。
func (t *approvalTicket) registerPair(cmd *ent.HcmCommand) error {
	if t.body.Pair == nil {
		return nil
	}
	reason, err := t.sealPairReason(cmd)
	if err != nil {
		return err
	}
	form, err := json.Marshal(map[string]int64{"reason": reason})
	if err != nil {
		return err
	}
	// 原始提交人保留在首修订，不因后续接手改变。
	d, err := t.pairDocket(form)
	if err != nil {
		return err
	}
	part := perstore.DocketParticipant{Docket: d, CommandID: cmd.ID, Role: "HANDLER", Actor: workActor(t.me)}
	return part.Add(t.ctx, t.Tx)
}

// sealPairReason 由统一资料库按实际企业、原单和命令登记独立合拆用途。
func (t *approvalTicket) sealPairReason(cmd *ent.HcmCommand) (int64, error) {
	store := t.nameStore()
	if store.Keys == nil {
		return 0, perstore.ErrVaultUnavailable
	}
	u := data.SecretUse{Tenant: t.row.TenantID, Book: t.row.BookID, Command: cmd.ID, Case: t.row.CaseID, Company: t.record.CompanyKey,
		Subject: t.body.Term.Resolution.FromKey, Scope: fmt.Sprintf("resolution:%d:reason", t.row.ID)}
	raw := []byte(t.pairReason)
	defer clear(raw)
	v, err := store.Write(t.ctx, t.Tx, data.SecretWrite{Use: u, Item: "REASON", Plain: raw})
	return v.ID, err
}

// pairDocket 核对对象为两个正式档案，申请自成原单，纠正关系另指向原批准。
func (t *approvalTicket) pairDocket(form []byte) (*ent.HcmPerDocket, error) {
	p, r := t.body, t.row
	store, err := per.RecordID(p.Store)
	if err != nil {
		return nil, ErrConflict
	}
	day, err := time.Parse(time.DateOnly, p.Term.Day)
	if err != nil {
		return nil, ErrConflict
	}
	return t.Tx.HcmPerDocket.Create().SetTenantID(r.TenantID).SetBookID(r.BookID).SetCaseID(r.CaseID).SetRootCaseID(r.CaseID).
		SetRevisionID(r.ID).SetKind("RESOLUTION").SetSubjectKey(p.Term.Resolution.FromKey).SetPersonID(p.Pair.From).SetCompanyKey(p.Term.Company).SetOrgID(store).
		SetOwnerMember(r.OwnerMemberID).SetOwnerBindingID(r.OwnerBindingID).SetStage("DRAFT").SetFillMode("SELF").SetFillEpoch(1).
		SetEffectiveOn(day).SetAllowedFields([]byte("[]")).SetBasisDigest(p.Digest).SetForm(form).Save(t.ctx)
}
