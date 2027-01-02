// 账号和员工档案对应的接口。只做登录、参数和原因的转换，核对规则都在目录层。
package service

import (
	"context"
	"errors"
	"log"

	kerr "github.com/go-kratos/kratos/v2/errors"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/roles"
)

// personLinkMessages 每个固定原因的状态码和提示。提示只说明该怎么办，不带人员和账号内容。
var personLinkMessages = map[directory.LinkReason]struct {
	code int    // 接口状态码
	text string // 页面提示
}{
	directory.LinkForbidden: {403, "只有系统管理员可以办理，撤回只能由提交人本人操作"},
	directory.LinkRoster:    {403, "你没有花名册查看范围，不能选员工，也不能通过申请"},
	directory.LinkSame:      {403, "提交人和员工本人都不能核对，请换另一位管理员办理"},
	directory.LinkInvalid:   {400, "请检查账号、员工和原因是否填写完整"},
	directory.LinkMissing:   {404, "账号或申请不存在，请刷新后重试"},
	// 以下都是办理期间情况有变，重新看过后可以继续。
	directory.LinkPerson:    {409, "这名员工不在你可以选择的范围内，请重新选择"},
	directory.LinkAccount:   {409, "这个账号已停用或有变化，请退回后重新提交"},
	directory.LinkPending:   {409, "这个账号或这名员工已有一份待核申请"},
	directory.LinkTaken:     {409, "这名员工已经对应了账号"},
	directory.LinkSubmitter: {409, "提交人的账号或资格有变化，请退回后重新提交"},
	directory.LinkChanged:   {409, "内容有变化，请刷新后重新核对"},
	directory.LinkName:      {409, "账号显示名与员工姓名不一致，请确认是同一个人后再通过"},
	directory.LinkClosed:    {409, "这份申请已经处理过了"},
	directory.LinkLastAdmin: {409, "办理后会没有系统管理员，请先增设另一位管理员"},
}

// personLinks 仅选账版开放，没有系统管理员资格的在这里就拒绝。
func (s *Platform) personLinks(ctx context.Context) (directory.PersonLinks, error) {
	u, err := s.enterpriseActor(ctx)
	if err != nil {
		return directory.PersonLinks{}, err
	}
	login, err := s.auth.Resolve(ctx, token(ctx))
	return directory.PersonLinks{UserEditor: directory.UserEditor{Store: s.directory, Access: s.roles, Actor: u, Token: token(ctx)}, Login: login}, err
}

// personLinkError 固定原因按上表返回。其余的权限、版本和存储问题归到同一组原因，不透露内部细节。
func personLinkError(err error) error {
	var reason directory.LinkReason
	switch {
	case err == nil:
		return nil
	case errors.As(err, &reason):
	// 锁账号和核验管理员时的失败不带固定原因，在这里归类。
	case errors.Is(err, roles.ErrForbidden), errors.Is(err, directory.ErrForbidden):
		reason = directory.LinkForbidden
	case errors.Is(err, roles.ErrConflict), errors.Is(err, directory.ErrConflict):
		reason = directory.LinkChanged
	case errors.Is(err, roles.ErrNotFound), errors.Is(err, directory.ErrNotFound):
		reason = directory.LinkMissing
	default:
		return personLinkFailure(err)
	}
	// 日志只有固定原因，没有账号和人员内容。
	log.Printf("【账号对应-拒绝】原因=%s", reason)
	m := personLinkMessages[reason]
	return kerr.New(m.code, string(reason), m.text)
}

// personLinkFailure 登录失效沿用平台原因，其余按服务暂不可用处理并记录错误类型。
func personLinkFailure(err error) error {
	if out := kerr.FromError(failure(err)); out.Code == 401 {
		return out
	}
	return kerr.ServiceUnavailable("PERSON_LINK_UNAVAILABLE", "暂时无法办理，数据没有改动，请稍后重试")
}

// FindPersonLinkCandidates 查询条件含姓名或工号，日志只记录分页。
func (s *Platform) FindPersonLinkCandidates(ctx context.Context, in *api.PersonLinkCandidateQuery) (*api.PersonLinkCandidates, error) {
	log.Printf("【账号对应-找员工】请求={page:%d pageSize:%d}", in.GetPage(), in.GetPageSize())
	p, err := s.personLinks(ctx)
	if err != nil {
		return nil, personLinkError(err)
	}
	out, err := p.Find(ctx, in)
	return out, personLinkError(err)
}

// SubmitPersonLink 原因可能含姓名，日志只记录账号编号。
func (s *Platform) SubmitPersonLink(ctx context.Context, in *api.PersonLinkSubmit) (*api.PersonLinkReceipt, error) {
	log.Printf("【账号对应-提交】请求={userId:%d accountVersion:%d}", in.GetUserId(), in.GetAccountVersion())
	p, err := s.personLinks(ctx)
	if err != nil {
		return nil, personLinkError(err)
	}
	out, err := p.Submit(ctx, in)
	return out, personLinkError(err)
}

// ListPersonLinks 待核和已处理分开列出。
func (s *Platform) ListPersonLinks(ctx context.Context, in *api.PersonLinkQuery) (*api.PersonLinks, error) {
	log.Printf("【账号对应-清单】请求={page:%d pageSize:%d}", in.GetPage(), in.GetPageSize())
	p, err := s.personLinks(ctx)
	if err != nil {
		return nil, personLinkError(err)
	}
	out, err := p.List(ctx, in)
	return out, personLinkError(err)
}

// ApprovePersonLink 通过后关联才生效。
func (s *Platform) ApprovePersonLink(ctx context.Context, in *api.PersonLinkApproval) (*api.PersonLinkReceipt, error) {
	log.Printf("【账号对应-通过】请求={id:%d acceptNameDifference:%t}", in.GetId(), in.GetAcceptNameDifference())
	p, err := s.personLinks(ctx)
	if err != nil {
		return nil, personLinkError(err)
	}
	out, err := p.Approve(ctx, in)
	return out, personLinkError(err)
}

// ReturnPersonLink 退回原因不写日志。
func (s *Platform) ReturnPersonLink(ctx context.Context, in *api.PersonLinkReturn) (*api.PersonLinkReceipt, error) {
	log.Printf("【账号对应-退回】请求={id:%d}", in.GetId())
	p, err := s.personLinks(ctx)
	if err != nil {
		return nil, personLinkError(err)
	}
	out, err := p.Return(ctx, in)
	return out, personLinkError(err)
}

// WithdrawPersonLink 只有提交人可以撤回。
func (s *Platform) WithdrawPersonLink(ctx context.Context, in *api.PersonLinkWithdrawal) (*api.PersonLinkReceipt, error) {
	log.Printf("【账号对应-撤回】请求={id:%d}", in.GetId())
	p, err := s.personLinks(ctx)
	if err != nil {
		return nil, personLinkError(err)
	}
	out, err := p.Withdraw(ctx, in)
	return out, personLinkError(err)
}
