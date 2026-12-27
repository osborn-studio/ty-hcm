// 当面激活的正式入口：用户管理发行或重发、本人凭票设密、用户管理回查结果。
package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmbook"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	cred "go-wind-admin/app/admin/service/internal/data/ent/usercredential"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/perlog"
	"go-wind-admin/app/admin/service/internal/roles"
)

// 激活命令的固定动作名与结果占位。
const (
	activationIssueAction   = "PER_ACTIVATION_ISSUE"   // 发行或重发
	activationConsumeAction = "PER_ACTIVATION_CONSUME" // 本人设密
)

// activationCommand 一次提交的固定受理键，重放只按该键回查。
type activationCommand struct {
	Tenant uint32 // 企业
	Book   int64  // 账套
	Actor  string // 操作者
	Action string // 动作
	Object string // 目标
	Key    string // 请求号
	Digest string // 输入摘要
}

// IssueActivation 用户管理当面核对本人后发行一次性凭据，重发即撤销旧票。
func (s *Platform) IssueActivation(ctx context.Context, req *api.ActivationIssueRequest) (*api.ActivationIssueReply, error) {
	return draftResult(personnelAction(ctx, func(ctx context.Context) (*api.ActivationIssueReply, error) {
		if req == nil || req.GetUserId() == 0 || !activationKeyOK(req.GetRequestId()) {
			return nil, roles.ErrInvalid
		}
		login, err := s.auth.Resolve(ctx, token(ctx))
		if err != nil {
			return nil, err
		}
		// 用户管理核实必须在当前企业账套内进行。
		if login.BookID <= 0 {
			return nil, roles.ErrForbidden
		}
		return s.issueActivation(ctx, login, req)
	}))
}

// issueActivation 锁内重查同请求，首次发行或重发都在同一事务保存命令。
func (s *Platform) issueActivation(ctx context.Context, login identity.Actor, req *api.ActivationIssueRequest) (*api.ActivationIssueReply, error) {
	var out *api.ActivationIssueReply
	err := s.directory.PersonnelTransaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		var err error
		out, err = s.issueLocked(ctx, tx, login, req)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// issueLocked 先按请求号回查，再取统一人事锁并在锁内重查。
func (s *Platform) issueLocked(ctx context.Context, tx *ent.Tx, login identity.Actor, req *api.ActivationIssueRequest) (*api.ActivationIssueReply, error) {
	q := issueCommand(login, req)
	if out, ok, err := s.issuePrior(ctx, tx, q); err != nil || ok {
		return out, err
	}
	svc := ActivationService{Actor: rolesFrom(login), Target: req.GetUserId(), Platform: activationVerifier{Actor: login, Target: req.GetUserId()}, Identity: s.auth}
	if err := svc.Lock(ctx, tx); err != nil {
		return nil, err
	}
	if out, ok, err := s.issuePrior(ctx, tx, q); err != nil || ok {
		return out, err
	}
	return s.issueNew(ctx, tx, login, req)
}

// issuePrior 同请求已有结果时只回原序号，绝不重新生成凭据。
func (s *Platform) issuePrior(ctx context.Context, tx *ent.Tx, q activationCommand) (*api.ActivationIssueReply, bool, error) {
	prior, err := activationPrior(ctx, tx, q, true)
	if err != nil || prior == nil {
		return nil, false, err
	}
	out, err := issueReplay(prior, q)
	return out, true, err
}

// issueNew 锁内核实后发行，命令与凭据在同一事务提交。
func (s *Platform) issueNew(ctx context.Context, tx *ent.Tx, login identity.Actor, req *api.ActivationIssueRequest) (*api.ActivationIssueReply, error) {
	svc := ActivationService{Actor: rolesFrom(login), Target: req.GetUserId(), Platform: activationVerifier{Actor: login, Target: req.GetUserId()}, Identity: s.auth}
	cmd, err := activationRecord(ctx, tx, issueCommand(login, req))
	if err != nil {
		return nil, err
	}
	return s.issueApply(ctx, issueAttempt{tx: tx, svc: svc, login: login, cmd: cmd})
}

// issueAttempt 一次已持锁的发行，核实、写票和完成命令不拆事务。
type issueAttempt struct {
	tx    *ent.Tx           // 已持锁事务
	svc   ActivationService // 本次发行服务
	login identity.Actor    // 已核经办人
	cmd   *ent.HcmCommand   // 事务内命令
}

// issueApply 只接受锁内核实的本人，成功后同一事务完成命令。
func (s *Platform) issueApply(ctx context.Context, in issueAttempt) (*api.ActivationIssueReply, error) {
	claim := ActivationClaim{Verb: "ISSUE", Operator: in.login.UserID, CommandID: in.cmd.ID}
	a, err := in.svc.VerifyLocked(ctx, in.tx, claim)
	if err != nil {
		return nil, err
	}
	a.Command = in.cmd.ID
	ticket, err := data.IssueActivation(ctx, in.tx, a)
	if err != nil {
		return nil, err
	}
	if err = activationComplete(ctx, in.tx, in.cmd, ticket.Number); err != nil {
		return nil, err
	}
	return &api.ActivationIssueReply{IssueNo: strconv.FormatInt(ticket.Number, 10), Token: ticket.Token, ExpiresAt: a.Expires.UTC().Format(time.RFC3339Nano)}, nil
}

// issueReplay 同请求只回原序号，不再生成或返回凭据。
func issueReplay(prior *ent.HcmCommand, q activationCommand) (*api.ActivationIssueReply, error) {
	if prior.RequestDigest != q.Digest || prior.ObjectKey != q.Object || prior.ActionCode != q.Action {
		return nil, roles.ErrConflict
	}
	number, err := strconv.ParseInt(prior.ResultRef, 10, 64)
	if err != nil || number <= 0 {
		return nil, roles.ErrConflict
	}
	return &api.ActivationIssueReply{IssueNo: prior.ResultRef}, nil
}

// issueCommand 固定本次发行的企业、账套、目标与请求摘要。
func issueCommand(login identity.Actor, req *api.ActivationIssueRequest) activationCommand {
	return activationCommand{Tenant: login.TenantID, Book: login.BookID, Actor: activationActorKey(login.UserID),
		Action: activationIssueAction, Object: fmt.Sprintf("user:%d", req.GetUserId()), Key: req.GetRequestId(),
		Digest: activationDigest("issue", strconv.FormatUint(uint64(login.TenantID), 10), strconv.FormatUint(uint64(req.GetUserId()), 10), req.GetRequestId())}
}

// ConsumeActivation 本人按原密码协议提交单次凭据，页面不携带账号或企业。
func (s *Platform) ConsumeActivation(ctx context.Context, req *api.ActivationConsumeRequest) (*api.ActivationConsumeReply, error) {
	return draftResult(personnelAction(ctx, func(ctx context.Context) (*api.ActivationConsumeReply, error) {
		if req == nil || req.GetIssueNo() == "" || req.GetToken() == "" || req.GetPassword() == "" || !activationKeyOK(req.GetRequestId()) {
			return nil, roles.ErrInvalid
		}
		return s.consumeActivation(ctx, req)
	}))
}

// consumeActivation 先按请求号回查原结果，再按票据定位本人并在锁内重核。
func (s *Platform) consumeActivation(ctx context.Context, req *api.ActivationConsumeRequest) (*api.ActivationConsumeReply, error) {
	var out *api.ActivationConsumeReply
	err := s.directory.PersonnelTransaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		var err error
		out, err = s.consumeLocked(ctx, tx, req)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// consumeLocked 公开入口先按请求号回查，再在锁内重核同一结果。
func (s *Platform) consumeLocked(ctx context.Context, tx *ent.Tx, req *api.ActivationConsumeRequest) (*api.ActivationConsumeReply, error) {
	if out, ok, err := consumePrior(ctx, tx, req); err != nil || ok {
		return out, err
	}
	return s.consumeGuarded(ctx, tx, req)
}

// consumeGuarded 按票据定位本人，取统一人事锁后再查同请求号。
func (s *Platform) consumeGuarded(ctx context.Context, tx *ent.Tx, req *api.ActivationConsumeRequest) (*api.ActivationConsumeReply, error) {
	found, err := consumeFound(ctx, tx, req)
	if err != nil {
		return nil, err
	}
	login := identity.Actor{TenantID: found.Tenant, UserID: found.User, Epoch: found.Epoch}
	svc := ActivationService{Actor: rolesFrom(login), Target: found.User, Platform: activationVerifier{Actor: login, Target: found.User}, Identity: s.auth}
	if err := svc.Lock(ctx, tx); err != nil {
		return nil, err
	}
	if out, ok, err := consumePrior(ctx, tx, req); err != nil || ok {
		return out, err
	}
	return s.consumeNew(ctx, tx, req, found)
}

// consumePrior 同请求号已有结果时只按摘要回原结果，不重新设密。
func consumePrior(ctx context.Context, tx *ent.Tx, req *api.ActivationConsumeRequest) (*api.ActivationConsumeReply, bool, error) {
	digest := activationDigest("consume", req.GetIssueNo(), req.GetToken(), req.GetPassword(), req.GetRequestId())
	prior, err := activationPriorKey(ctx, tx, req.GetRequestId())
	if err != nil || prior == nil {
		return nil, false, err
	}
	used := prior.RequestDigest == digest && prior.ActionCode == activationConsumeAction && prior.Outcome == "COMPLETED"
	if !used {
		return nil, true, roles.ErrConflict
	}
	return &api.ActivationConsumeReply{Used: true}, true, nil
}

// consumeNew 锁内核实本人后设密，命令与结果同一事务提交。
func (s *Platform) consumeNew(ctx context.Context, tx *ent.Tx, req *api.ActivationConsumeRequest, found data.Activation) (*api.ActivationConsumeReply, error) {
	// 票号只接受正十进制整数。
	number, err := activationNumber(req.GetIssueNo())
	if err != nil {
		return nil, err
	}
	// 命令记录与票据同源，重放只回原结果。
	q, err := consumeCommand(ctx, tx, req, found)
	if err != nil {
		return nil, err
	}
	cmd, err := activationRecord(ctx, tx, q)
	if err != nil {
		return nil, err
	}
	// 设密和命令完成使用同一事务。
	in := consumeAttempt{tx: tx, req: req, found: found, number: number, cmd: cmd}
	if err = s.consumeApply(ctx, in); err != nil {
		return nil, err
	}
	return &api.ActivationConsumeReply{Used: true}, nil
}

// consumeAttempt 一次已持锁的本人设密，命令号与票据同源。
type consumeAttempt struct {
	tx     *ent.Tx
	req    *api.ActivationConsumeRequest
	found  data.Activation
	number int64
	cmd    *ent.HcmCommand
}

// consumeApply 在锁内再次核实本人，再按原密码协议设密并完成命令。
func (s *Platform) consumeApply(ctx context.Context, a consumeAttempt) error {
	login := identity.Actor{TenantID: a.found.Tenant, UserID: a.found.User, Epoch: a.found.Epoch}
	svc := ActivationService{Actor: rolesFrom(login), Target: a.found.User, Platform: activationVerifier{Actor: login, Target: a.found.User}, Identity: s.auth}
	claim := ActivationClaim{Verb: "CONSUME", Ticket: data.ActivationTicket{Number: a.number, Token: a.req.GetToken()}, Operator: a.found.User, CommandID: a.cmd.ID}
	verified, err := svc.VerifyLocked(ctx, a.tx, claim)
	if err != nil {
		return err
	}
	in := ActivationInput{Ticket: claim.Ticket, Encoded: a.req.GetPassword()}
	if err = svc.ConsumeLocked(ctx, a.tx, verified, in); err != nil {
		return err
	}
	return activationComplete(ctx, a.tx, a.cmd, a.number)
}

// consumeFound 只按票号和未消费票据定位本人，其他差异由后续锁内复核。
func consumeFound(ctx context.Context, tx *ent.Tx, req *api.ActivationConsumeRequest) (data.Activation, error) {
	number, err := activationNumber(req.GetIssueNo())
	if err != nil {
		return data.Activation{}, err
	}
	return data.LocateActivation(ctx, tx.Client(), number, req.GetToken())
}

// activationNumber 票号只接受正十进制整数。
func activationNumber(text string) (int64, error) {
	number, err := strconv.ParseInt(text, 10, 64)
	if err != nil || number <= 0 {
		return 0, roles.ErrInvalid
	}
	return number, nil
}

// consumeCommand 本人入口没有当前账套，命令仍须落在本企业一个有效账套上。
func consumeCommand(ctx context.Context, tx *ent.Tx, req *api.ActivationConsumeRequest, found data.Activation) (activationCommand, error) {
	book, err := activationBook(ctx, tx, found.Tenant)
	if err != nil {
		return activationCommand{}, err
	}
	return activationCommand{Tenant: found.Tenant, Book: int64(book), Actor: activationActorKey(found.User), Action: activationConsumeAction,
		Object: fmt.Sprintf("user:%d", found.User), Key: req.GetRequestId(), Digest: activationDigest("consume", req.GetIssueNo(), req.GetToken(), req.GetPassword(), req.GetRequestId())}, nil
}

// ReadActivationResult 用户管理只回查状态和时刻，不返回凭据摘要或原文。
func (s *Platform) ReadActivationResult(ctx context.Context, req *api.ActivationResultRequest) (*api.ActivationResultReply, error) {
	return draftResult(personnelAction(ctx, func(ctx context.Context) (*api.ActivationResultReply, error) {
		if req == nil || req.GetUserId() == 0 {
			return nil, roles.ErrInvalid
		}
		login, err := s.auth.Resolve(ctx, token(ctx))
		if err != nil {
			return nil, err
		}
		return s.readActivation(ctx, login, req.GetUserId())
	}))
}

// readActivation 结果回查也必须走用户管理权限和系统事务。
func (s *Platform) readActivation(ctx context.Context, login identity.Actor, target uint32) (*api.ActivationResultReply, error) {
	var out *api.ActivationResultReply
	err := s.directory.PersonnelTransaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		if err := activationReadable(ctx, tx, login); err != nil {
			return err
		}
		var err error
		out, err = activationResult(ctx, tx, login.TenantID, target)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// activationReadable 只允许当前企业有用户管理查看权的人回查。
func activationReadable(ctx context.Context, tx *ent.Tx, login identity.Actor) error {
	codes, err := directory.Codes(ctx, tx.Client(), login)
	if err != nil {
		return err
	}
	if !directory.Allowed(codes, "user", false) {
		return roles.ErrForbidden
	}
	return nil
}

// activationBook 本人入口没有当前账套，取本企业最早启用账套承载命令。
func activationBook(ctx context.Context, tx *ent.Tx, tenant uint32) (uint32, error) {
	row, err := tx.HcmBook.Query().Where(hcmbook.TenantID(int64(tenant)), hcmbook.StatusEQ("ENABLED")).Order(ent.Asc("id")).First(ctx)
	if err != nil {
		return 0, roles.ErrConflict
	}
	return uint32(row.ID), nil
}

// activationResult 只取本企业账号主凭据的当前状态与时刻。
func activationResult(ctx context.Context, tx *ent.Tx, tenant, target uint32) (*api.ActivationResultReply, error) {
	u, err := tx.User.Query().Where(user.TenantID(tenant), user.ID(target)).Only(ctx)
	if err != nil {
		return nil, roles.ErrForbidden
	}
	row, err := tx.UserCredential.Query().Where(cred.UserID(target), cred.TenantID(tenant)).Order(ent.Desc("id")).First(ctx)
	if err != nil {
		return nil, roles.ErrForbidden
	}
	return activationReply(u, row), nil
}

// activationReply 只发布状态和时刻，不含摘要、原文或失效原因。
func activationReply(u *ent.User, row *ent.UserCredential) *api.ActivationResultReply {
	out := &api.ActivationResultReply{}
	if u.Status != nil {
		out.Status = string(*u.Status)
	}
	if row.IssueNo != nil {
		out.IssueNo = strconv.FormatInt(*row.IssueNo, 10)
	}
	if row.ActivateTokenUsedAt != nil {
		out.UsedAt = row.ActivateTokenUsedAt.UTC().Format(time.RFC3339Nano)
	}
	if row.ActivateTokenExpiresAt != nil {
		out.ExpiresAt = row.ActivateTokenExpiresAt.UTC().Format(time.RFC3339Nano)
	}
	return out
}

// activationPrior 只按企业、操作者、动作和请求号回查；书套为空时按目标限定。
func activationPrior(ctx context.Context, tx *ent.Tx, q activationCommand, scoped bool) (*ent.HcmCommand, error) {
	query := tx.HcmCommand.Query().Where(hcmcommand.TenantID(int64(q.Tenant)), hcmcommand.ActorKey(q.Actor),
		hcmcommand.ActionCode(q.Action), hcmcommand.RequestKey(q.Key))
	if q.Book > 0 {
		query = query.Where(hcmcommand.BookID(q.Book))
	}
	if !scoped {
		query = query.Where(hcmcommand.ObjectKey(q.Object))
	}
	row, err := query.Only(ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	return row, err
}

// activationPriorKey 公开入口只凭随机请求号回查，摘要仍须一致才回原结果。
func activationPriorKey(ctx context.Context, tx *ent.Tx, key string) (*ent.HcmCommand, error) {
	row, err := tx.HcmCommand.Query().Where(hcmcommand.RequestKey(key), hcmcommand.ActionCode(activationConsumeAction)).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	return row, err
}

// activationRecord 先落事务内占位命令，业务失败随事务回滚。
func activationRecord(ctx context.Context, tx *ent.Tx, q activationCommand) (*ent.HcmCommand, error) {
	trace := perlog.Trace(ctx)
	if trace == "" {
		trace = rand.Text()
	}
	b := tx.HcmCommand.Create().SetTenantID(int64(q.Tenant)).SetActorKey(q.Actor).SetActionCode(q.Action).
		SetObjectKey(q.Object).SetRequestKey(q.Key).SetRequestDigest(q.Digest).SetTraceID(trace).
		SetOutcome("COMPLETED").SetResultRef("-")
	if q.Book > 0 {
		b.SetBookID(q.Book)
	}
	return b.Save(ctx)
}

// activationComplete 同一事务写入原命令结果，提交后才对外可见。
func activationComplete(ctx context.Context, tx *ent.Tx, cmd *ent.HcmCommand, number int64) error {
	return tx.HcmCommand.UpdateOneID(cmd.ID).SetOutcome("COMPLETED").SetResultRef(strconv.FormatInt(number, 10)).Exec(ctx)
}

// activationDigest 输入摘要只保留不可逆结果。
func activationDigest(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:])
}

// activationActorKey 与命令域同一操作者格式。
func activationActorKey(user uint32) string { return fmt.Sprintf("user:%d", user) }

// activationKeyOK 请求号限长且不含控制字符。
func activationKeyOK(key string) bool {
	return key != "" && len(key) <= 128 && strings.IndexFunc(key, func(r rune) bool { return r < 0x20 || r == 0x7f }) < 0
}

// rolesFrom 只把会话已验证的字段交给统一锁。
func rolesFrom(a identity.Actor) roles.Actor {
	return roles.Actor{TenantID: a.TenantID, UserID: a.UserID, MembershipID: a.MembershipID, BookID: a.BookID, Epoch: a.Epoch, Admin: a.Admin}
}
