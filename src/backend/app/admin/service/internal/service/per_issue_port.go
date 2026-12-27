// 0034 直接发单端口把同一规划接到 IssueService，不另建开户或规则。
package service

import (
	"context"
	"crypto/rand"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	command "go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"strconv"
)

// IssuePortAdapter 在调用方事务内复用目录的直接发单规划。
type IssuePortAdapter struct {
	Access    directory.SelfAccess        // 当前已登录经办人
	Materials func(int64) data.SecretRepo // 同一企业密钥目录
	issue     data.EntryIssue             // 本次已核发单依据
}

// NewIssuePort 每个命令单独构造，避免跨请求复用已核范围。
func NewIssuePort(access directory.SelfAccess, materials func(int64) data.SecretRepo) *IssuePortAdapter {
	return &IssuePortAdapter{Access: access, Materials: materials}
}

// LockIssue 只接受直接发起，先按已核登记生成命令再返回范围。
func (p *IssuePortAdapter) LockIssue(ctx context.Context, tx *ent.Tx, q ManualEntry) (IssueScope, error) {
	// 端口只承接直接发起，登记和账号必须完整。
	if p == nil || p.Access.Store == nil || tx == nil || q.Draft != (EntryDraftRef{}) || q.Login == "" || q.Name == "" {
		return IssueScope{}, roles.ErrInvalid
	}
	in := &api.PersonnelIssueRequest{Registration: q.Registration, Login: q.Login, Name: q.Name, Mode: q.Mode,
		ProxyKind: q.Proxy.Kind, ProxyDetail: q.Proxy.Detail, RequestId: q.RequestID, Confirmed: q.Confirmed, Terms: manualTerms(q.Terms)}
	// 目录在调用方事务内重新规划本单范围。
	plan, err := p.Access.LockDirect(ctx, tx, in, time.Now().UTC())
	if err != nil {
		return IssueScope{}, err
	}
	// 命令与本单登记同号，重放只回读原结果。
	id, err := p.command(ctx, tx, q, plan)
	if err != nil {
		return IssueScope{}, err
	}
	plan.Issue.Registration.Command = id
	p.issue = plan.Issue
	return IssueScope{Issue: plan.Issue, Catalog: plan.Catalog}, nil
}

// SealIssue 用同一安排和代录原因密封，不允许端口自写密文。
func (p *IssuePortAdapter) SealIssue(ctx context.Context, tx *ent.Tx, id int64, t IssuedTerms) (data.EntryRefs, error) {
	if p == nil || p.Materials == nil || p.issue.Registration.Key == "" {
		return data.EntryRefs{}, roles.ErrInvalid
	}
	plan := directory.EntryIssuePlan{Issue: p.issue, Offer: t.Offer,
		Proxy: directory.IssueProxy{Kind: t.Proxy.Kind, Detail: t.Proxy.Detail}, Tenant: int64(p.issue.Registration.Tenant)}
	return (IssuedTerms{Offer: t.Offer, Proxy: t.Proxy}).Seal(p.Materials(plan.Tenant), plan.Issue)(ctx, tx, id)
}

// command 同一请求号只复用原命令，重放由仓储回读原单。
func (p *IssuePortAdapter) command(ctx context.Context, tx *ent.Tx, q ManualEntry, plan *directory.EntryIssuePlan) (int64, error) {
	// 同一请求号只复用原命令，重复提交不另开户。
	a := p.Access.User
	row, err := tx.HcmCommand.Query().Where(command.TenantID(int64(a.TenantID)), command.BookID(a.BookID),
		command.ActionCode("PER_ENTRY_ISSUE"), command.ObjectKey("entry:"+q.Registration), command.RequestKey(q.RequestID)).Only(ctx)
	if err == nil {
		return row.ID, nil
	}
	if !ent.IsNotFound(err) {
		return 0, err
	}
	// 新命令的操作人取当前有效实名绑定。
	b, err := tx.HcmPersonBinding.Query().Where(hcmpersonbinding.UserID(int64(a.UserID)), hcmpersonbinding.EndedAtIsNil()).Only(ctx)
	if err != nil {
		return 0, roles.ErrConflict
	}
	// 登记入口后由仓储回填原单结果。
	out, err := tx.HcmCommand.Create().SetTenantID(int64(a.TenantID)).SetBookID(a.BookID).SetActorKey(b.PersonKey).
		SetActionCode("PER_ENTRY_ISSUE").SetObjectKey("entry:" + q.Registration).SetRequestKey(q.RequestID).
		SetRequestDigest(plan.Digest).SetTraceID(rand.Text()).SetOutcome("ACCEPTED").SetResultRef("pending").Save(ctx)
	if err != nil {
		return 0, err
	}
	return out.ID, nil
}

// manualTerms 只复制已核手工安排，页面值不能经端口改写。
func manualTerms(t per.EntryTerms) *api.PersonnelIssueTerms {
	return &api.PersonnelIssueTerms{Company: t.Company, Store: strconv.FormatUint(uint64(t.Store), 10), Position: t.Position,
		Start: t.Start, Employment: t.Employment, ProbationEnd: t.ProbationEnd, NoProbation: t.NoProbation,
		Supervisor: t.Supervisor, Seat: t.Seat, ExemptReason: t.ExemptReason, PayGroup: t.PayGroup, Amount: t.Amount}
}
