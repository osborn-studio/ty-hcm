// 误开专号保护和复核依托原单办理锁、受理号和审计事件，历史结果不能替换当前核对。
package directory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmcase"
	ev "go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	g "go-wind-admin/app/admin/service/internal/data/ent/hcmperregistration"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// ErrOwnershipChanged 已处理、版本变化和归属不明统一要求重新核实。
var ErrOwnershipChanged = errors.New("本单已处理、账号归属不明或办理依据已变，请刷新后重新核对。")

// ownershipReceipt 事件仅保存不可逆摘要和受控引用，不保存证件和说明正文。
type ownershipReceipt struct {
	Original   uint32           // 核对选定的账号
	Checker    ownershipChecker // 核对时的身份
	Basis      string           // 两方锁内快照
	Conclusion string           // 用户管理结论
	State      string           // 办理状态
	Access     int64            // 暂停的入口
	Version    int64            // 入口版本
	Epoch      int64            // 暂停后的代次
	Secret     int64            // 密封说明
}

// ownershipWork 不跨事务复用身份或上次回执。
type ownershipWork struct {
	*approvalTicket
	target data.EntryRegistration     // 本次重建的核准本人
	input  *api.EntryOwnershipRequest // 本次请求
	doc    *ent.HcmPerDocket          // 在办入职单
	access *ent.HcmPerEntryAccess     // 唯一在用入口
	reg    *ent.HcmPerRegistration    // 同一登记
	last   int64                      // 上次受理
	proof  ownershipReceipt           // 锁内回执
}

// EntryOwnership 企业锁内重读同账套原单，不接受请求指定经办身份。
func (w Workflow) EntryOwnership(ctx context.Context, q *api.EntryOwnershipRequest) (*api.EntryOwnershipReply, error) {
	id, err := ParseRecordID(q.GetCaseId())
	if err != nil {
		return nil, ErrInvalid
	}
	var out *api.EntryOwnershipReply
	// 保护动作不要求办理人绑定，仍用 WithWork 的企业写锁并重验用户管理写权。
	err = w.ownershipTransaction(ctx, id, q, func(x *workSession) error {
		v, e := x.ownershipWork(id, q)
		if e != nil {
			return e
		}
		out, e = v.handle()
		return e
	})
	if ent.IsNotFound(err) || ent.IsNotSingular(err) {
		return nil, ErrOwnershipChanged
	}
	return out, err
}

// ownershipWork 核对单一当前入职修订及其办理稿。
func (x *workSession) ownershipWork(id int64, q *api.EntryOwnershipRequest) (*ownershipWork, error) {
	rows, err := x.ownershipTickets(id)
	if err != nil {
		return nil, err
	}
	if len(rows) != 1 || rows[0].owners == nil || rows[0].row.FormKey != "entry" {
		return nil, ErrForbidden
	}
	return &ownershipWork{approvalTicket: rows[0], doc: rows[0].owners.docket, input: q}, nil
}

// ownershipTickets 仅允许有用户管理写权的未绑定账号暂停，不授予核对和复核权。
func (x *workSession) ownershipTickets(id int64) ([]*approvalTicket, error) {
	if x.me != nil {
		return x.approvalTickets(id)
	}
	codes, err := Codes(x.ctx, x.Tx.Client(), x.subject)
	if err != nil || !Allowed(codes, "user", true) {
		return nil, ErrForbidden
	}
	row, err := x.Tx.HcmCase.Query().Where(c.TenantID(int64(x.Actor.TenantID)), c.BookID(x.Actor.BookID), c.ID(id), c.BusinessCode("PER")).Only(x.ctx)
	if err != nil {
		return nil, err
	}
	return x.protectionTicket(row)
}

// protectionTicket 限定原单最新入职修订，不打开员工详情。
func (x *workSession) protectionTicket(row *ent.HcmCase) ([]*approvalTicket, error) {
	id := row.ID
	rev, err := x.Tx.HcmRevision.Query().Where(r.TenantID(row.TenantID), r.BookID(row.BookID), r.CaseID(id), r.RevisionNo(row.CurrentNo), r.FormKey("entry")).Only(x.ctx)
	if err != nil {
		return nil, err
	}
	owners, err := x.caseOwners(map[int64]*ent.HcmCase{id: row})
	if err != nil {
		return nil, err
	}
	t := &approvalTicket{ticket: &ticket{workSession: x, record: row, row: rev}, owners: owners[id]}
	return []*approvalTicket{t}, nil
}

// manager 当前账套的用户管理写权与当面发行凭据使用同一口径。
func (v *ownershipWork) manager() bool {
	codes, err := Codes(v.ctx, v.Tx.Client(), v.subject)
	return err == nil && Allowed(codes, "user", true)
}

// handler 现经办仍需具有本单门店的完整入职办理授权。
func (v *ownershipWork) handler() bool {
	if !v.currentOwner() {
		return false
	}
	r, err := (SelfAccess{User: v.subject}).personnelSnapshot(v.ctx, v.Tx.Client(), v.Now)
	return err == nil && r.matchStoreKey(v.body.Store, "entry")
}

// handle 权限检查在回执检索前，未获权人不能探测原单是否暂停。
func (v *ownershipWork) handle() (*api.EntryOwnershipReply, error) {
	if !v.manager() && !v.handler() {
		return nil, ErrForbidden
	}
	var err error
	v.last, v.proof, err = latestOwnership(v.ctx, v.Tx, v.doc)
	if err != nil {
		return nil, err
	}
	// 已办完的结果仍可回查，不再开放本人资料。
	if v.input.Action == "READ" && v.proof.State == "TRANSFERRED" {
		return v.reply(), nil
	}
	if err := v.load(); err != nil {
		return nil, err
	}
	return v.dispatch()
}

// dispatch 对比原单和上一笔回执，防止重复提交或覆盖另一人结果。
func (v *ownershipWork) dispatch() (*api.EntryOwnershipReply, error) {
	q, d := v.input, v.doc
	if !validOwnership(q) {
		return nil, ErrInvalid
	}
	if q.Action == "READ" {
		return v.read()
	}
	if q.Previous != fmt.Sprint(v.last) || q.RevisionId != fmt.Sprint(d.RevisionID) || q.Version != fmt.Sprint(d.Version) {
		return nil, ErrOwnershipChanged
	}
	return v.write()
}

// ownershipNote 不接受空白、控制符或过长的核对依据。
func ownershipNote(note string) bool {
	return strings.TrimSpace(note) != "" && utf8.RuneCountInString(note) <= 500 && strings.IndexFunc(note, unicode.IsControl) < 0
}

// latestOwnership 只查本账套同一单据最后的已办事件，供查锁和受理时分别复核。
func latestOwnership(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket) (int64, ownershipReceipt, error) {
	row, err := tx.HcmEvent.Query().Where(ev.TenantID(d.TenantID), ev.BookID(d.BookID), ev.ObjectKey(caseRef(d.CaseID)),
		ev.EventCodeHasPrefix("PER_OWNERSHIP_"), ev.Outcome("COMPLETED")).Order(ent.Desc(ev.FieldID)).First(ctx)
	if ent.IsNotFound(err) {
		return 0, ownershipReceipt{}, nil
	}
	if err != nil {
		return 0, ownershipReceipt{}, err
	}
	// 不完整回执不可按首次办理受理。
	var log struct{ Receipt ownershipReceipt }
	if row.CommandID == nil || json.Unmarshal(row.Details, &log) != nil || log.Receipt.State == "" {
		return 0, ownershipReceipt{}, ErrOwnershipChanged
	}
	return *row.CommandID, log.Receipt, nil
}

// closedOwnershipStage 保护动作覆盖待到岗等在办阶段，不重新打开已结束的原单。
func closedOwnershipStage(stage string) bool {
	switch stage {
	case "APPLIED", "CANCELLED", "COMPLETED", "TERMINATED":
		return true
	}
	return false
}

// load 同一原单、当前修订、登记、入口四处必须一致。
func (v *ownershipWork) load() error {
	d := v.doc
	if d.RevisionID != v.row.ID || d.Kind != "ENTRY" || closedOwnershipStage(d.Stage) {
		return ErrOwnershipChanged
	}
	r, err := v.Tx.HcmPerEntryAccess.Query().Where(a.TenantID(d.TenantID), a.BookID(d.BookID), a.CaseID(d.CaseID), a.StateNEQ("INVALID")).ForUpdate().Only(v.ctx)
	if err != nil {
		return err
	}
	if !r.Dedicated || r.State != "WRITABLE" && r.State != "PENDING" {
		return ErrOwnershipChanged
	}
	// 不允许借本单更改同名或跨公司登记。
	v.access = r
	v.reg, err = v.Tx.HcmPerRegistration.Query().Where(g.ID(r.RegistrationID), g.CaseID(d.CaseID), g.TenantID(d.TenantID), g.IssueBookID(d.BookID),
		g.CompanyKey(d.CompanyKey), g.SubjectKey(d.SubjectKey), g.StateIn("ACCEPTED", "VERIFIED"), g.BodyDigestNotNil()).ForUpdate().Only(v.ctx)
	return err
}

// write 命令、保护动作、密封说明和事件全部成功才提交。
func (v *ownershipWork) write() (*api.EntryOwnershipReply, error) {
	q, d := v.input, v.doc
	if v.profileStore.Keys == nil {
		return nil, perstore.ErrVaultUnavailable
	}
	raw, err := json.Marshal(q)
	if err != nil {
		return nil, err
	}
	defer clear(raw)
	digest, err := v.profileStore.Keys.EntryIntent(d.TenantID, raw)
	if err != nil {
		return nil, err
	}
	// 只保存资料密钥生成的请求摘要。
	req := flow.Request{TenantID: v.Actor.TenantID, BookID: d.BookID, ActorKey: v.personnelActor(workActor(v.me).BindingID), ActionCode: "PER_OWNERSHIP_" + q.Action,
		ObjectKey: caseRef(d.CaseID), RequestKey: q.RequestId, Digest: orgDigest(digest)}
	return v.accept(req)
}

// accept 同一操作人重复请求号不再次执行。
func (v *ownershipWork) accept(req flow.Request) (*api.EntryOwnershipReply, error) {
	old, err := v.prior(req)
	if err != nil {
		return nil, err
	}
	if old != nil {
		return nil, ErrOwnershipChanged
	}
	cmd, err := v.workSession.record(req, fmt.Sprint(v.doc.RevisionID), "COMPLETED")
	if err != nil {
		return nil, err
	}
	return v.apply(cmd)
}

// apply 暂停不算身份核对，原单和绑定保持原状。
func (v *ownershipWork) apply(cmd *ent.HcmCommand) (*api.EntryOwnershipReply, error) {
	if v.input.Action != "PAUSE" {
		return v.checkOrReview(cmd)
	}
	if v.last != 0 && v.proof.State != "RESTORED" {
		return nil, ErrOwnershipChanged
	}
	k := v.expiry(cmd.ID)
	if err := k.PauseEntry(v.ctx, v.Tx, v.doc.SubjectKey); err != nil {
		return nil, err
	}
	v.proof = ownershipReceipt{State: "PAUSED", Access: k.Access, Version: k.Version, Epoch: k.Epoch + 1}
	return v.finish(cmd)
}

// expiry 只使用在办入口中的原用户和代次。
func (v *ownershipWork) expiry(command int64) data.EntryExpiry {
	r := v.access
	return data.EntryExpiry{Tenant: v.Actor.TenantID, User: uint32(r.UserID), Epoch: r.Epoch, Access: r.ID, Version: r.Version, At: v.Now, Command: command}
}

// finish 核对说明独立密封，事件只登记引用和版本。
func (v *ownershipWork) finish(cmd *ent.HcmCommand) (*api.EntryOwnershipReply, error) {
	u := v.use(cmd.ID)
	raw := []byte(v.input.Reason)
	defer clear(raw)
	ref, err := v.profileStore.Write(v.ctx, v.Tx, data.SecretWrite{Use: u, Item: "REASON", Plain: raw})
	if err != nil {
		return nil, err
	}
	v.proof.Secret = ref.ID
	return v.publishReceipt(cmd)
}

// publishReceipt 上一笔已受理命令号即下一步的前序凭据。
func (v *ownershipWork) publishReceipt(cmd *ent.HcmCommand) (*api.EntryOwnershipReply, error) {
	d := v.doc
	if v.proof.State == "TRANSFERRED" {
		row, err := v.Tx.HcmPerDocket.Get(v.ctx, d.ID)
		if err != nil {
			return nil, err
		}
		v.doc = row
	}
	_, err := v.log(cmd, cmd.ObjectKey, workLog{Revision: v.row.RevisionNo, Before: d.Version, After: v.doc.Version, Receipt: v.proof})
	if err != nil {
		return nil, err
	}
	v.last = cmd.ID
	return v.reply(), nil
}
