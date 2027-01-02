// 当面激活的正式入口：用户管理发行或重发、本人凭票设密、用户管理回查结果。
package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	kerr "github.com/go-kratos/kratos/v2/errors"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	epoch "go-wind-admin/app/admin/service/internal/data/ent/hcmaccountepoch"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	cred "go-wind-admin/app/admin/service/internal/data/ent/usercredential"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/perlog"
	"go-wind-admin/app/admin/service/internal/roles"
)

// errActivationReplayIntegrity 同域重放记录多于一行时按数据完整性错误拒绝。
var errActivationReplayIntegrity = errors.New("激活命令重放记录不完整")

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

// issueLocked 先取统一人事锁并重验当前权限与绑定，再按可信域回查原命令。
func (s *Platform) issueLocked(ctx context.Context, tx *ent.Tx, login identity.Actor, req *api.ActivationIssueRequest) (*api.ActivationIssueReply, error) {
	svc := ActivationService{Actor: rolesFrom(login), Target: req.GetUserId(), Platform: activationVerifier{Actor: login, Target: req.GetUserId()}, Identity: s.auth}
	if err := svc.Lock(ctx, tx); err != nil {
		return nil, err
	}
	if err := verifyIssueActor(ctx, tx, login); err != nil {
		return nil, err
	}
	if err := activationSeen(ctx, tx, login, req.GetUserId()); err != nil {
		return nil, err
	}
	q := issueCommand(login, req)
	if out, ok, err := s.issuePrior(ctx, tx, q); err != nil || ok {
		return out, err
	}
	return s.issueNew(ctx, tx, login, req)
}

// verifyIssueActor 锁内重验当前账号代次、成员和目录用户维护权限。
func verifyIssueActor(ctx context.Context, tx *ent.Tx, login identity.Actor) error {
	// 绑定和账号状态先于权限复核。
	if err := verifyIssuerBinding(ctx, tx, login); err != nil {
		return err
	}
	return verifyIssuerCodes(ctx, tx, login)
}

// verifyIssuerBinding 当前账号代次和正常状态必须与登录会话一致。
func verifyIssuerBinding(ctx context.Context, tx *ent.Tx, login identity.Actor) error {
	ok, err := tx.HcmAccountEpoch.Query().Where(epoch.ID(int64(login.UserID)), epoch.Version(login.Epoch)).Exist(ctx)
	if err != nil {
		return err
	}
	// 绑定或代次已变化的旧会话不得继续发行。
	if !ok {
		return roles.ErrForbidden
	}
	active, err := tx.User.Query().Where(user.ID(login.UserID), user.TenantID(login.TenantID),
		user.StatusEQ(user.StatusNormal), user.DeletedAtIsNil()).Exist(ctx)
	if err != nil {
		return err
	}
	if !active {
		return roles.ErrForbidden
	}
	return nil
}

// verifyIssuerCodes 每次发行和重放都按当前角色重新核目录用户维护权。
func verifyIssuerCodes(ctx context.Context, tx *ent.Tx, login identity.Actor) error {
	codes, err := directory.Codes(ctx, tx.Client(), login)
	if err != nil {
		return err
	}
	// 只读权限不能发行，撤权后重放同样在这里被拦下。
	if !directory.Allowed(codes, "user", true) {
		return roles.ErrForbidden
	}
	return nil
}

// issuePrior 同请求已有结果时只回原序号，绝不重新生成凭据。
func (s *Platform) issuePrior(ctx context.Context, tx *ent.Tx, q activationCommand) (*api.ActivationIssueReply, bool, error) {
	prior, err := activationPrior(ctx, tx, q)
	if err != nil || prior == nil {
		return nil, false, err
	}
	out, err := issueReplay(ctx, tx, prior, q)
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

// issueReplay 同请求先核原受理，再回当前最新可见发行序号且不返凭据。
func issueReplay(ctx context.Context, tx *ent.Tx, prior *ent.HcmCommand, q activationCommand) (*api.ActivationIssueReply, error) {
	// 原受理必须对应同一摘要、对象和动作。
	if prior.RequestDigest != q.Digest || prior.ObjectKey != q.Object || prior.ActionCode != q.Action {
		return nil, roles.ErrConflict
	}
	number, err := strconv.ParseInt(prior.ResultRef, 10, 64)
	if err != nil || number <= 0 {
		return nil, roles.ErrConflict
	}
	target, ok := activationActorUser(q.Object)
	if !ok {
		return nil, roles.ErrConflict
	}
	// 重发后重放只更新可见序号，绝不写票或返回凭据。
	latest, ok, err := latestIssueNo(ctx, tx, q.Tenant, target)
	if err != nil {
		return nil, err
	}
	if ok {
		return &api.ActivationIssueReply{IssueNo: latest}, nil
	}
	return &api.ActivationIssueReply{IssueNo: prior.ResultRef}, nil
}

// latestIssueNo 取目标账号当前有效主凭据的发行序号。
func latestIssueNo(ctx context.Context, tx *ent.Tx, tenant, target uint32) (string, bool, error) {
	row, err := tx.UserCredential.Query().Where(cred.UserID(target), cred.TenantID(tenant),
		cred.IsPrimary(true), cred.DeletedAtIsNil()).Order(ent.Desc("id")).First(ctx)
	if ent.IsNotFound(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	// 没有序号的旧凭据没有最新可见结果。
	if row.IssueNo == nil || *row.IssueNo <= 0 {
		return "", false, nil
	}
	return strconv.FormatInt(*row.IssueNo, 10), true, nil
}

// issueCommand 固定本次发行的企业、账套、目标与请求摘要。
func issueCommand(login identity.Actor, req *api.ActivationIssueRequest) activationCommand {
	return activationCommand{Tenant: login.TenantID, Book: login.BookID, Actor: activationActorKey(login),
		Action: activationIssueAction, Object: fmt.Sprintf("user:%d", req.GetUserId()), Key: req.GetRequestId(),
		Digest: activationDigest("issue", strconv.FormatUint(uint64(login.TenantID), 10), strconv.FormatUint(uint64(req.GetUserId()), 10), req.GetRequestId())}
}

// ConsumeActivation 本人按原密码协议提交单次凭据，页面不携带账号或企业。
func (s *Platform) ConsumeActivation(ctx context.Context, req *api.ActivationConsumeRequest) (*api.ActivationConsumeReply, error) {
	return draftResult(personnelAction(ctx, func(ctx context.Context) (*api.ActivationConsumeReply, error) {
		// 与登录、续期共用来源合计，无效请求同样计入。
		if err := s.visit(ctx, errPERBusy); err != nil {
			return nil, err
		}
		if req == nil || req.GetIssueNo() == "" || req.GetToken() == "" || req.GetPassword() == "" || !activationKeyOK(req.GetRequestId()) {
			return nil, roles.ErrInvalid
		}
		return s.consumeLimited(ctx, req)
	}))
}

// consumeLimited 先占用票据号的一次机会再核对凭据，成功或依赖故障时退回。
func (s *Platform) consumeLimited(ctx context.Context, req *api.ActivationConsumeRequest) (*api.ActivationConsumeReply, error) {
	number, err := activationNumber(req.GetIssueNo())
	if err != nil {
		return nil, err
	}
	// 按解析后的数值计数，前导零或正号不能另开一份次数。
	ticket := strconv.FormatInt(number, 10)
	if wait, ok := s.gate.Ticket(ticket); !ok {
		retryAfter(ctx, wait)
		return nil, errPERBusy
	}
	out, err := s.consumeActivation(ctx, req)
	// 对外归为服务故障的错误没有得出票据结论。
	if err == nil || kerr.Code(personnelStatus(err)) >= 500 {
		s.gate.TicketRefund(ticket)
	}
	return out, err
}

// consumeActivation 先由主凭据核定企业和本人，再查原命令或在锁内重核。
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

// consumeLocked 未匹配票据或回执不访问命令；已消费回执不能进入设密流程。
func (s *Platform) consumeLocked(ctx context.Context, tx *ent.Tx, req *api.ActivationConsumeRequest) (*api.ActivationConsumeReply, error) {
	number, err := activationNumber(req.GetIssueNo())
	if err != nil {
		return nil, err
	}
	ticket := data.ActivationTicket{Number: number, Token: req.GetToken()}
	found, err := data.LocateActivationRequest(ctx, tx.Client(), ticket, consumeDigest(req))
	if err != nil {
		return nil, err
	}
	// 同一请求只能回查本票所属企业和账号，不能从命令反推票据归属。
	out, ok, err := consumeReplay(ctx, tx, found, req)
	if err != nil || ok {
		return out, err
	}
	if found.Command > 0 {
		return nil, errActivationReplayIntegrity
	}
	return s.consumeGuarded(ctx, tx, req, found)
}

// consumeReplay 可信企业和目标账号内最多取两行，重复或不一致均拒绝。
func consumeReplay(ctx context.Context, tx *ent.Tx, found data.Activation, req *api.ActivationConsumeRequest) (*api.ActivationConsumeReply, bool, error) {
	digest := consumeDigest(req)
	query := tx.HcmCommand.Query().Where(hcmcommand.TenantID(int64(found.Tenant)), hcmcommand.ObjectKey(fmt.Sprintf("user:%d", found.User)),
		hcmcommand.ActionCode(activationConsumeAction), hcmcommand.RequestKey(req.GetRequestId()), hcmcommand.RequestDigest(digest))
	// 票据已用时再按消费事件的主键定位原命令。
	if found.Command > 0 {
		query.Where(hcmcommand.ID(found.Command))
	}
	rows, err := query.Limit(2).All(ctx)
	if err != nil || len(rows) == 0 {
		return nil, false, err
	}
	// 原账号代次、已用事件与命令必须同时一致，不能借其他企业或他人命令确认。
	if len(rows) > 1 || !activationReplayValid(rows[0], digest, found.Epoch, req.GetIssueNo()) {
		return nil, false, errActivationReplayIntegrity
	}
	return consumeReplayScoped(ctx, tx, rows[0], digest)
}

// consumeReplayScoped 按原命令的企业、账套、账号、动作和请求号再查唯一行。
func consumeReplayScoped(ctx context.Context, tx *ent.Tx, row *ent.HcmCommand, digest string) (*api.ActivationConsumeReply, bool, error) {
	scoped := activationCommand{Tenant: uint32(row.TenantID), Book: *row.BookID, Actor: row.ActorKey,
		Action: row.ActionCode, Object: row.ObjectKey, Key: row.RequestKey, Digest: row.RequestDigest}
	prior, err := activationPrior(ctx, tx, scoped)
	if err != nil {
		return nil, false, err
	}
	// 可信域内必须仍回原命令本身。
	if prior == nil || prior.ID != row.ID || prior.RequestDigest != digest {
		return nil, false, errActivationReplayIntegrity
	}
	return &api.ActivationConsumeReply{Used: true}, true, nil
}

// consumeDigest 固定本人设密请求摘要，包含票号、票据、密文和请求号。
func consumeDigest(req *api.ActivationConsumeRequest) string {
	return activationDigest("consume", req.GetIssueNo(), req.GetToken(), req.GetPassword(), req.GetRequestId())
}

// activationReplayValid 原命令的企业、账套、账号、动作和请求号须自洽。
func activationReplayValid(row *ent.HcmCommand, digest string, epoch int64, issue string) bool {
	if row == nil || row.TenantID <= 0 || row.BookID == nil || *row.BookID <= 0 ||
		row.Outcome != "COMPLETED" || row.ActionCode != activationConsumeAction || row.RequestDigest != digest {
		return false
	}
	user, ok := activationActorUser(row.ObjectKey)
	if !ok {
		return false
	}
	// 操作者须为同一账号且含有效成员和代次。
	actor, ok := activationActorParts(row.ActorKey)
	if !ok || actor.User != user || actor.Member == 0 || actor.Epoch != epoch {
		return false
	}
	number, err := activationNumber(issue)
	return err == nil && row.ResultRef == strconv.FormatInt(number, 10)
}

// consumeGuarded 按票据定位本人，取统一人事锁并从待入职单取账套和成员。
func (s *Platform) consumeGuarded(ctx context.Context, tx *ent.Tx, req *api.ActivationConsumeRequest, found data.Activation) (*api.ActivationConsumeReply, error) {
	// 首次激活只用预查定位取锁，锁内仍完整核对票据。
	login := identity.Actor{TenantID: found.Tenant, UserID: found.User, Epoch: found.Epoch}
	svc := ActivationService{Actor: rolesFrom(login), Target: found.User, Platform: activationVerifier{Actor: login, Target: found.User}, Identity: s.auth}
	if err := svc.Lock(ctx, tx); err != nil {
		return nil, err
	}
	// 锁内从待入职单取成员和账套，再查同域原命令。
	route, err := data.ActivationRoute(ctx, tx, found.Tenant, found.User)
	if err != nil {
		return nil, err
	}
	found.Member, found.Book = route.Member, route.Book
	q := consumeCommand(found, req)
	if out, ok, err := consumePrior(ctx, tx, q); err != nil || ok {
		return out, err
	}
	return s.consumeNew(ctx, tx, req, found)
}

// consumePrior 同企业、账套、账号、动作和请求号已有结果时只回原结果。
func consumePrior(ctx context.Context, tx *ent.Tx, q activationCommand) (*api.ActivationConsumeReply, bool, error) {
	prior, err := activationPrior(ctx, tx, q)
	if err != nil || prior == nil {
		return nil, false, err
	}
	used := prior.RequestDigest == q.Digest && prior.ActionCode == activationConsumeAction &&
		prior.Outcome == "COMPLETED" && prior.ObjectKey == q.Object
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
	q := consumeCommand(found, req)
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
	login := identity.Actor{TenantID: a.found.Tenant, UserID: a.found.User, MembershipID: a.found.Member, BookID: a.found.Book, Epoch: a.found.Epoch}
	svc := ActivationService{Actor: rolesFrom(login), Target: a.found.User, Platform: activationVerifier{Actor: login, Target: a.found.User}, Identity: s.auth}
	claim := ActivationClaim{Verb: "CONSUME", Ticket: data.ActivationTicket{Number: a.number, Token: a.req.GetToken()}, Operator: a.found.User, CommandID: a.cmd.ID}
	verified, err := svc.VerifyLocked(ctx, a.tx, claim)
	if err != nil {
		return err
	}
	in := ActivationInput{Ticket: claim.Ticket, Encoded: a.req.GetPassword(), Receipt: a.cmd.RequestDigest}
	if err = svc.ConsumeLocked(ctx, a.tx, verified, in); err != nil {
		return err
	}
	return activationComplete(ctx, a.tx, a.cmd, a.number)
}

// activationNumber 票号只接受正十进制整数。
func activationNumber(text string) (int64, error) {
	number, err := strconv.ParseInt(text, 10, 64)
	if err != nil || number <= 0 {
		return 0, roles.ErrInvalid
	}
	return number, nil
}

// consumeCommand 本人入口的账套取票据对应待入职单，actor_key 与发行域同构。
func consumeCommand(found data.Activation, req *api.ActivationConsumeRequest) activationCommand {
	return activationCommand{Tenant: found.Tenant, Book: found.Book, Actor: activationActorKey(identity.Actor{UserID: found.User, MembershipID: found.Member, Epoch: found.Epoch}),
		Action: activationConsumeAction, Object: fmt.Sprintf("user:%d", found.User), Key: req.GetRequestId(), Digest: consumeDigest(req)}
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
		if err := activationSeen(ctx, tx, login, target); err != nil {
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

// activationSeen 目标账号要在用户目录的查看范围里，看不到的和不存在的答复相同。
func activationSeen(ctx context.Context, tx *ent.Tx, login identity.Actor, target uint32) error {
	ok, err := directory.SeesUser(ctx, tx.Client(), login, target)
	if err == nil && !ok {
		return roles.ErrForbidden
	}
	return err
}

// activationResult 只取本企业账号主凭据的当前状态与时刻。
func activationResult(ctx context.Context, tx *ent.Tx, tenant, target uint32) (*api.ActivationResultReply, error) {
	u, err := tx.User.Query().Where(user.TenantID(tenant), user.ID(target), user.DeletedAtIsNil()).Only(ctx)
	if err != nil {
		return nil, roles.ErrForbidden
	}
	row, err := tx.UserCredential.Query().Where(cred.UserID(target), cred.TenantID(tenant),
		cred.IsPrimary(true), cred.DeletedAtIsNil()).Order(ent.Desc("id")).First(ctx)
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

// activationPrior 只按可信企业、账套、账号、动作和请求号回查，多行按完整性拒绝。
func activationPrior(ctx context.Context, tx *ent.Tx, q activationCommand) (*ent.HcmCommand, error) {
	if q.Tenant == 0 || q.Book <= 0 || q.Actor == "" || q.Action == "" || q.Key == "" {
		return nil, nil
	}
	rows, err := tx.HcmCommand.Query().Where(hcmcommand.TenantID(int64(q.Tenant)), hcmcommand.BookID(q.Book),
		hcmcommand.ActorKey(q.Actor), hcmcommand.ActionCode(q.Action), hcmcommand.RequestKey(q.Key)).All(ctx)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	// 同一可信域和请求号只能存在一条原命令。
	if len(rows) > 1 {
		return nil, errActivationReplayIntegrity
	}
	return rows[0], nil
}

// activationActorUser 解析命令对象中的账号标识。
func activationActorUser(object string) (uint32, bool) {
	if !strings.HasPrefix(object, "user:") {
		return 0, false
	}
	n, err := strconv.ParseUint(strings.TrimPrefix(object, "user:"), 10, 32)
	if err != nil || fmt.Sprintf("user:%d", n) != object {
		return 0, false
	}
	return uint32(n), true
}

// activationActor 保存命令操作者键中的账号、成员和会话代次。
type activationActor struct {
	User   uint32 // 账号
	Member uint32 // 企业成员
	Epoch  int64  // 会话代次
}

// activationActorParts 解析账号、成员和代次组成的命令操作者键。
func activationActorParts(key string) (activationActor, bool) {
	var actor activationActor
	_, err := fmt.Sscanf(key, "user:%d:member:%d:epoch:%d", &actor.User, &actor.Member, &actor.Epoch)
	// 仅接受可逆向还原的完整键，拒绝前后缀噪声。
	if err != nil || fmt.Sprintf("user:%d:member:%d:epoch:%d", actor.User, actor.Member, actor.Epoch) != key {
		return activationActor{}, false
	}
	return actor, true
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

// activationActorKey 与现有访问主体组成一致，含账号、成员和会话代次。
func activationActorKey(a identity.Actor) string {
	return fmt.Sprintf("user:%d:member:%d:epoch:%d", a.UserID, a.MembershipID, a.Epoch)
}

// activationKeyOK 请求号限长且不含控制字符。
func activationKeyOK(key string) bool {
	return key != "" && len(key) <= 128 && strings.IndexFunc(key, func(r rune) bool { return r < 0x20 || r == 0x7f }) < 0
}

// rolesFrom 只把会话已验证的字段交给统一锁。
func rolesFrom(a identity.Actor) roles.Actor {
	return roles.Actor{TenantID: a.TenantID, UserID: a.UserID, MembershipID: a.MembershipID, BookID: a.BookID,
		Epoch: a.Epoch, Admin: a.Admin, Choice: a.Choice, SelectionEnabled: a.SelectionEnabled}
}
