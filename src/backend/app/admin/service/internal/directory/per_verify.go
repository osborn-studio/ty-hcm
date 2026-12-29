// 代录、逐项核验和当面核对共用原单锁、当前经办、动作权限、命令回查和审计事件。
package directory

import (
	"context"
	"fmt"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/policy"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// VerifyTarget 页面持有的原单、修订、办理版本和填写代次。
type VerifyTarget struct {
	Case     int64 // 原单
	Revision int64 // 当前修订
	Version  int64 // 办理版本
	Epoch    int64 // 填写代次
}

// VerifyCommand 一次经办类受理：动作权限名、页面版本、请求号和服务端规范化摘要。
type VerifyCommand struct {
	Target        VerifyTarget // 页面版本
	Kind          string       // 资料目录的原子动作：proxyFill、verify 或 inPerson
	Action        string       // 代录证据动作：SAVE、START、EDIT、UPHOLD、REOPEN 或 WITNESS
	Request       string       // 请求号
	Summary       string       // 服务端对规范化业务值算出的受控摘要
	LegacySummary string       // 同一业务值在升级前的普通摘要编码，只用于回读已按该编码受理的原命令
}

// VerifyWork 只在一次受理的回调内有效。调用人不提供身份、归属、权限及原登记。
type VerifyWork struct {
	t       *approvalTicket       // 本次锁内重新读取的原单
	Doc     *ent.HcmPerDocket     // 当前办理稿
	Fields  perstore.FieldVersion // 本次门店资料矩阵
	Request flow.Request          // 已核身份和原单版本
	Prior   bool                  // 已有受理回执
	Now     time.Time             // 业务时刻
	Zone    string                // 公司当地时区
	Actor   flow.Actor            // 本次办理人
	Account roles.Actor           // 当前登录账号、企业和账套
	Epoch   int64                 // 实际账号代次
	Aliases map[string]string     // 企业核准的归属
}

// ParseRecordID 规范十进制字符串转正编号，不接受前导零、符号或空白。
func ParseRecordID(raw string) (int64, error) {
	n, err := per.RecordID(raw)
	if err != nil || fmt.Sprint(n) != raw {
		return 0, ErrInvalid
	}
	return n, nil
}

// ParseVerifyTarget 四个编号都必须是规范十进制字符串，不接受前导零或符号。
func ParseVerifyTarget(q *api.EntryVerifyTarget) (VerifyTarget, error) {
	k := VerifyTarget{}
	if q == nil {
		return k, ErrInvalid
	}
	ids := []struct {
		raw string // 原文
		out *int64 // 解析结果
	}{{q.CaseId, &k.Case}, {q.RevisionId, &k.Revision}, {q.Version, &k.Version}, {q.FillEpoch, &k.Epoch}}
	for _, id := range ids {
		n, err := ParseRecordID(id.raw)
		if err != nil {
			return VerifyTarget{}, ErrInvalid
		}
		*id.out = n
	}
	return k, nil
}

// VerifyEntry 对每次点击重新核权；目标版本、填写代或经办代次不符即拒绝，重试不换内容。
func (w Workflow) VerifyEntry(ctx context.Context, q VerifyCommand, run func(context.Context, *ent.Tx, *VerifyWork) error) error {
	if !verifyKind(q.Kind) || !validKey(q.Request) || q.Summary == "" || run == nil {
		return ErrInvalid
	}
	return w.runPERScope(ctx, &data.PERApprovalScope{Case: q.Target.Case}, true, func(x *workSession) error {
		work, err := x.verifyTicket(q)
		if err != nil {
			return err
		}
		return entryEditError(run(x.ctx, x.Tx, work))
	})
}

// VerifyEntryRead 回读当前核验状态，仍走同一企业锁和动作权限，不写命令或审计事件。
func (w Workflow) VerifyEntryRead(ctx context.Context, caseID int64, run func(context.Context, *ent.Tx, *VerifyWork) error) error {
	if caseID <= 0 || run == nil {
		return ErrInvalid
	}
	// 与写入共用同一企业锁和选账口径，回读不能另开一条路径。
	return w.runPERScope(ctx, &data.PERApprovalScope{Case: caseID}, true, func(x *workSession) error {
		rows, err := x.approvalTickets(caseID)
		if err != nil {
			return err
		}
		if len(rows) != 1 {
			return ErrForbidden
		}
		work, err := rows[0].verifyRead()
		if err != nil {
			return err
		}
		return entryEditError(run(x.ctx, x.Tx, work))
	})
}

// verifyKind 只认资料目录中的三个经办类原子动作。
func verifyKind(kind string) bool {
	return kind == "proxyFill" || kind == "verify" || kind == "inPerson"
}

// verifyTicket 已有审批工作台读取器同时覆盖未填稿和批准后的核实记录。
func (x *workSession) verifyTicket(q VerifyCommand) (*VerifyWork, error) {
	rows, err := x.approvalTickets(q.Target.Case)
	if err != nil {
		return nil, err
	}
	if len(rows) != 1 {
		return nil, ErrForbidden
	}
	return rows[0].verifyWork(q)
}

// verifyRead 回读按当前阶段核同类动作权限，沿用实际办理动作的获权，不再比对页面版本。
func (t *approvalTicket) verifyRead() (*VerifyWork, error) {
	actions := map[string][]string{
		"VERIFY": {"verify", "proxyFill"}, "RETURNED": {"verify", "proxyFill"}, "ARRIVAL": {"inPerson", "verify"},
	}[t.owners.docket.Stage]
	// 未列阶段只认代录回读。
	if len(actions) == 0 {
		actions = []string{"proxyFill"}
	}
	// 任一份阶段内实际办理动作获权即可回读状态。
	last := ErrForbidden
	for _, action := range actions {
		work, err := t.verifyLoad(action)
		if err == nil {
			return work, nil
		}
		last = err
	}
	return nil, last
}

// verifyWork 只限当前账套、本店在职单上的获权经办，页面版本必须与锁内一致。
func (t *approvalTicket) verifyWork(q VerifyCommand) (*VerifyWork, error) {
	// 待到岗核实只准当前经办按完整当面核对权限处理，不能再用代录写权。
	if q.Action == "UPHOLD" && t.owners != nil && t.owners.docket != nil && t.owners.docket.Stage == "ARRIVAL" {
		q.Kind = "inPerson"
	}
	x, err := t.verifyLoad(q.Kind)
	if err != nil {
		return nil, err
	}
	// 同一请求先按原摘要回查，已命中的重试只回读原受理，不因请求自身升级版本误判。
	if err := x.prior(q); err != nil {
		return nil, err
	}
	d := x.Doc
	if !x.Prior && (d.RevisionID != q.Target.Revision || d.Version != q.Target.Version || d.FillEpoch != q.Target.Epoch) {
		return nil, ErrConflict
	}
	return x, nil
}

// verifyLoad 只确认当前账套、本店在职单上的获权经办并装入门店资料矩阵。
func (t *approvalTicket) verifyLoad(kind string) (*VerifyWork, error) {
	if t.owners == nil || t.row.FormKey != "entry" || !t.matchesDocket(t.owners.docket) {
		return nil, ErrForbidden
	}
	d := t.owners.docket
	state := d.Stage
	if kind == "verify" {
		state = t.verificationStep(d)
	}
	if !t.handlerPermit(t.me, kind, state) {
		return nil, ErrForbidden
	}
	return t.reviewWork()
}

// reviewWork 已核实本次办理资格后，按当前门店加载资料矩阵。
func (t *approvalTicket) reviewWork() (*VerifyWork, error) {
	d := t.owners.docket
	fields, err := perstore.LoadFieldVersions(t.ctx, t.Tx.Client(), d.TenantID, []string{d.CompanyKey})
	if err != nil {
		return nil, err
	}
	f, ok := fields.Resolve(d.CompanyKey, d.OrgID)
	if !ok {
		return nil, ErrForbidden
	}
	return &VerifyWork{t: t, Doc: d, Fields: f, Now: t.Now, Zone: t.team.Book.TimeZone, Actor: workActor(t.me), Account: t.Actor, Epoch: t.Actor.Epoch, Aliases: t.aliases}, nil
}

// verificationStep 审批退回的本人稿允许当前经办重核或点名补交，仍按核验职责逐项授权。
// 只识别正式发单产生的后继草稿，代录稿另须经办重新签送后才到核验。
func (t *approvalTicket) verificationStep(d *ent.HcmPerDocket) string {
	if d.Stage != "RETURNED" || d.Kind != "ENTRY" || d.FillMode != "SELF" || t.body.Issued == nil {
		return d.Stage
	}
	if t.row.PreviousID == nil || t.row.ApprovalState != "DRAFT" || t.me == nil || !t.matchesDocket(d) {
		return d.Stage
	}
	if d.OwnerMember != int64(t.me.MembershipID) || d.OwnerBindingID != t.me.BindingID {
		return d.Stage
	}
	return "VERIFY"
}

// handlerPermit 经办类动作没有流程节点，按当前账套、本店、动作和阶段核一份完整授权。
func (t *approvalTicket) handlerPermit(m *scopeproof.Colleague, action, state string) bool {
	if m == nil || m.Person == "" || t.body.Data == nil {
		return false
	}
	q := policy.Request{Tenant: int64(t.Actor.TenantID), Book: t.Actor.BookID, Member: int64(m.MembershipID), At: t.Now,
		Date: t.body.Data.GetArrivalDate(), Menu: "personnel", Action: action, State: state, Actor: m.Person, Objects: []string{t.body.Object}}
	return t.storePermit(m, q, t.body.Store)
}

// proxyAction 由实际请求和既有证据决定审计动作，重试不能换成另一条命令。
func (x *VerifyWork) proxyAction(q VerifyCommand) (string, error) {
	switch q.Action {
	case "", "PROXY_SAVE", "TO_PROXY", "TO_SELF":
		return "SAVE", nil
	case "PROXY_SUBMIT":
		started, err := x.HasProxyEvidence(x.t.ctx)
		if err != nil {
			return "", err
		}
		// 已签署后再改走独立编辑动作。
		if started {
			return "EDIT", nil
		}
		return "START", nil
	case "UPHOLD", "REOPEN", "WITNESS":
		return q.Action, nil
	default:
		return "", ErrInvalid
	}
}

// prior 相同请求号只能重放同一内容，命中后只回读不再执行。
func (x *VerifyWork) prior(q VerifyCommand) error {
	t, d := x.t, x.Doc
	x.Request = flow.Request{TenantID: t.Actor.TenantID, BookID: d.BookID, ActorKey: t.personnelActor(x.Actor.BindingID),
		ObjectKey: caseRef(d.CaseID), RequestKey: q.Request, Digest: orgDigest(q.Kind, q.Target, q.Summary, x.Actor)}
	if err := x.bindAction(q); err != nil {
		return err
	}
	old, err := t.prior(x.Request)
	if err != nil {
		return err
	}
	x.Prior = old != nil
	return nil
}

// bindAction 逐项核验按自己的请求键回读。代录首次签署重试仍须查原签署受理。
func (x *VerifyWork) bindAction(q VerifyCommand) error {
	if q.Kind == "verify" {
		x.Request.ActionCode = "PER_VERIFY_" + q.Kind
		x.Request.Digest = x.recordedDigest(q)
		return nil
	}
	action, err := x.proxyAction(q)
	if err != nil {
		return err
	}
	// 代录按实际动作区分保存、签署和编辑。
	x.Request.ActionCode = "PER_PROXY_" + action
	if action == "EDIT" {
		return x.priorSignature()
	}
	return nil
}

// RecordProxyAction 按既有代录证据要求写 PER_PROXY 动作命令，再复用统一受理与审计。
func (x *VerifyWork) RecordProxyAction(kind string, before, after int64, receipt map[string]string) (*ent.HcmCommand, error) {
	x.Request.ActionCode = "PER_PROXY_" + kind
	return x.Record(before, after, receipt)
}

// recordedDigest 原命令摘要恰等于本次业务值的升级前编码时沿用，否则保持本次受控摘要，不做失败回退。
func (x *VerifyWork) recordedDigest(q VerifyCommand) string {
	if q.LegacySummary == "" {
		return x.Request.Digest
	}
	old, err := x.t.priorRow(x.Request)
	if err != nil || old == nil || old.RequestDigest == x.Request.Digest {
		return x.Request.Digest
	}
	if legacy := orgDigest(q.Kind, q.Target, q.LegacySummary, x.Actor); old.RequestDigest == legacy {
		return legacy
	}
	return x.Request.Digest
}

// Record 受理与审计事件同事务提交；回执只含步骤和确认状态，不含资料。
func (x *VerifyWork) Record(before, after int64, receipt map[string]string) (*ent.HcmCommand, error) {
	t := x.t
	c, err := t.workSession.record(x.Request, fmt.Sprint(x.Doc.RevisionID), "COMPLETED")
	if err != nil {
		return nil, err
	}
	_, err = t.log(c, x.Request.ObjectKey, workLog{Revision: t.row.RevisionNo, Before: before, After: after, Receipt: receipt})
	return c, err
}

// priorSignature 首次签署后动作变成 EDIT，原请求重试仍按 START 的原摘要回查。
func (x *VerifyWork) priorSignature() error {
	initial := x.Request
	initial.ActionCode = "PER_PROXY_START"
	if _, err := x.t.priorRow(initial); err == nil {
		x.Request = initial
	} else if !ent.IsNotFound(err) {
		return err
	}
	return nil
}
