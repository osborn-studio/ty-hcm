// 重开是独立发单，复用人员受理的账号锁、企业锁、旧单锁及未知提交回查。
package directory

import (
	"context"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"time"
)

// ReissueWork 只在一次受理的回调内有效。调用人不提供身份、归属、权限及原登记。
type ReissueWork struct {
	t            *approvalTicket         // 本次锁内重新取得的旧单
	Doc          *ent.HcmPerDocket       // 结束版
	Registration *ent.HcmPerRegistration // 已核本人
	Fields       perstore.FieldVersion   // 本次门店权限
	Request      flow.Request            // 已核身份和原单版本
	Key          string                  // 企业内唯一的新登记键
	Prior        bool                    // 已有受理回执
	Now          time.Time               // 业务时刻
	Zone         string                  // 公司当地时区
	Actor        flow.Actor              // 本次发起人
	Epoch        int64                   // 实际账号代次
	Aliases      map[string]string       // 企业核准的归属
}

// ReissueEntry 对每次点击重新核权，重试不允许换到其他原单或借用其他版本。
func (w Workflow) ReissueEntry(ctx context.Context, q *api.EntryReissueRequest, run func(context.Context, *ent.Tx, *ReissueWork) (int64, error)) (int64, error) {
	id, err := per.RecordID(q.GetCaseId())
	version, verr := per.RecordID(q.GetEndVersion())
	if err != nil || verr != nil || fmt.Sprint(id) != q.CaseId || fmt.Sprint(version) != q.EndVersion || !validKey(q.RequestId) || run == nil {
		return 0, ErrInvalid
	}
	var result int64
	// 事务内重新读取原单和现行授权。
	err = w.runPERScope(ctx, &data.PERApprovalScope{Case: id, Reissue: true}, true, func(x *workSession) error {
		work, e := x.reissueTicket(id, version, q.RequestId)
		if e != nil {
			return e
		}
		result, e = run(x.ctx, x.Tx, work)
		return entryEditError(e)
	})
	return result, err
}

// reissueTicket 已有审批工作台读取器同时覆盖未填稿和批准后的终止记录。
func (x *workSession) reissueTicket(id, version int64, request string) (*ReissueWork, error) {
	rows, err := x.approvalTickets(id)
	if err != nil {
		return nil, err
	}
	if len(rows) != 1 {
		return nil, ErrForbidden
	}
	return rows[0].reissueWork(version, request)
}

// reissueWork 旧经办与重开人可以不同，只限当前账套、本公司、本店入职办理人。
func (t *approvalTicket) reissueWork(version int64, request string) (*ReissueWork, error) {
	if t.owners == nil || t.row.FormKey != "entry" || t.body.Issued == nil || !t.permit(t.me, "entry", "submit", "DRAFT") {
		return nil, ErrForbidden
	}
	d := t.owners.docket
	if !t.matchesDocket(d) || d.RootCaseID != d.CaseID || d.Version != version || d.EffectiveOn == nil || d.EmploymentID != nil || d.Stage != "CANCELLED" && d.Stage != "TERMINATED" {
		return nil, ErrConflict
	}
	reg, err := t.issuedRegistration(d)
	if err != nil {
		return nil, err
	}
	return t.reissueGrant(d, reg, request)
}

// reissueGrant 当前门店以本次核准矩阵重新判定发单权限。
func (t *approvalTicket) reissueGrant(d *ent.HcmPerDocket, reg *ent.HcmPerRegistration, request string) (*ReissueWork, error) {
	fields, err := perstore.LoadFieldVersions(t.ctx, t.Tx.Client(), d.TenantID, []string{d.CompanyKey})
	if err != nil {
		return nil, err
	}
	// 不授予原经办的代录权，不借原单签名读工资。
	f, ok := fields.Resolve(d.CompanyKey, d.OrgID)
	if !ok || !f.Matrix.Allows("handle", "name", false) || !f.Matrix.Allows("arrange", "salary", true) {
		return nil, ErrForbidden
	}
	x := &ReissueWork{t: t, Doc: d, Registration: reg, Fields: f, Now: t.Now, Zone: t.team.Book.TimeZone, Actor: workActor(t.me), Epoch: t.Actor.Epoch, Aliases: t.aliases}
	return x, x.prior(request)
}

// prior 登记键不含点击人及请求号，防止换人或换请求号再次建单。
func (x *ReissueWork) prior(request string) error {
	t, d := x.t, x.Doc
	x.Key = orgDigest("PER_REISSUE", d.TenantID, d.BookID, d.CaseID, d.Version)
	x.Request = flow.Request{TenantID: t.Actor.TenantID, BookID: d.BookID, ActorKey: t.personnelActor(x.Actor.BindingID), ActionCode: "PER_REISSUE", ObjectKey: caseRef(d.CaseID), RequestKey: request, Digest: orgDigest(x.Key, x.Actor)}
	old, err := t.prior(x.Request)
	if err != nil {
		return err
	}
	if old != nil && old.ResultRef != x.Key {
		return ErrConflict
	}
	x.Prior = old != nil
	return nil
}

// NewIssue 在确认无旧回执之后创建受理。号码仅检查，不提前占用。
func (x *ReissueWork) NewIssue(day string) (data.EntryIssue, error) {
	t, d := x.t, x.Doc
	q := t.numberReference("")
	q.Lookup.Root, q.Lookup.Start = d.SubjectKey, day
	if err := t.staffHistory(q, d); err != nil {
		return data.EntryIssue{}, numberError(err)
	}
	if err := q.CheckReissue(t.ctx, t.Tx); err != nil {
		return data.EntryIssue{}, numberError(err)
	}
	// 受理号生成在发单之前，后续失败时随新单回滚。
	c, err := t.workSession.record(x.Request, x.Key, "COMPLETED")
	if err != nil {
		return data.EntryIssue{}, err
	}
	g := data.EntryRegistration{Tenant: t.Actor.TenantID, Book: d.BookID, Issuer: x.Actor.MemberID, Company: d.CompanyKey, Subject: d.SubjectKey, Key: x.Key,
		Command: c.ID, At: x.Now, VerifiedRef: *x.Registration.VerifiedRef, BodyDigest: orgDigest(x.Key, d.BasisDigest, day), ScopeDigest: orgDigest(x.Actor, d.OrgID, x.Fields)}
	return data.EntryIssue{Registration: g, Binding: x.Actor.BindingID, Store: uint32(d.OrgID), Start: day, Mode: "SELF"}, nil
}

// Receipt 只登记关联及版本，不复制原单事由、个人资料或确认结论。
func (x *ReissueWork) Receipt(command, id int64) error {
	t := x.t
	c, err := t.Tx.HcmCommand.Get(t.ctx, command)
	if err != nil {
		return err
	}
	_, err = t.log(c, x.Request.ObjectKey, workLog{Revision: t.row.RevisionNo, Before: x.Doc.Version, Receipt: map[string]int64{"newCase": id}})
	return err
}
