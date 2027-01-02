// 本人改密码、管理员当面发重置凭据、本人用凭据设新密码的对外接口。
// 密码、凭据、登录名和账号编号都不进日志，只记动作、结果和耗时。
package service

import (
	"context"
	"errors"
	"fmt"

	kerr "github.com/go-kratos/kratos/v2/errors"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	// 权限沿用用户管理，口令规则沿用登录和首次激活。
	"go-wind-admin/app/admin/service/internal/accountdirectory"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/passwords"
	"go-wind-admin/app/admin/service/internal/roles"
)

// 服务层自己的拒绝原因，文字即日志中的原因。
var (
	errPasswordWrong = errors.New("wrong") // 本人改密码时旧密码不对。
	errPasswordStore = errors.New("store") // 数据源没有装配。
)

// 一次提交的长度上限，超过的在核对之前就拒绝。
const (
	passwordNameLimit   = 256  // 登录名。
	passwordTicketLimit = 128  // 重置凭据，含手抄时多出的空格。
	passwordCipherLimit = 1024 // 传输密文，与登录相同。
)

// passwordRefusals 给页面的原因码和文字。凭据不能用时不说明是哪一种，避免被用来猜账号。
var passwordRefusals = []feishuRefusal{
	{passwords.ErrInvalid, 400, "PASSWORD_INVALID", "内容没有填完整，请检查后再提交"},
	{passwords.ErrWeak, 400, "PASSWORD_WEAK", "新密码要 12 到 72 字节，不能全是空格。字母和数字一个算 1 字节，汉字一个算 3 字节"},
	{passwords.ErrSame, 400, "PASSWORD_SAME", "新密码不能和旧密码一样"},
	{errPasswordWrong, 403, "PASSWORD_WRONG", "旧密码不对，请重新输入"},
	{passwords.ErrTicket, 403, "PASSWORD_RESET_INVALID", "登录名或凭据不对，或者凭据已过期、已用过。请找系统管理员重新发"},
	// 以下只有用户管理员看得到。
	{passwords.ErrSelf, 409, "PASSWORD_RESET_SELF", "不能给自己重置，请在头像菜单里用旧密码修改"},
	{passwords.ErrDisabled, 409, "PASSWORD_RESET_DISABLED", "账号已停用，不能重置密码"},
	{passwords.ErrDeparted, 409, "PASSWORD_RESET_DEPARTED", "这个人已经离职，不能重置密码"},
	{passwords.ErrAdmin, 409, "PASSWORD_RESET_ADMIN", "对方也是系统管理员，不能由一个人重置。请对方用飞书登录"},
	{passwords.ErrMissing, 404, "ACCOUNT_NOT_FOUND", "账号不存在或不可访问"},
	{roles.ErrForbidden, 403, "ACCOUNT_FORBIDDEN", "当前无用户管理权限"},
	{accountdirectory.ErrInvalid, 400, "PASSWORD_INVALID", "内容没有填完整，请检查后再提交"},
	{accountdirectory.ErrNotFound, 404, "ACCOUNT_NOT_FOUND", "账号不存在或不可访问"},
}

// passwordFailure 换成对外错误和日志里的原因。没有列出的按登录原有分类处理，日志只写类型。
func passwordFailure(err error) (error, string) {
	for _, row := range passwordRefusals {
		if errors.Is(err, row.cause) {
			return kerr.New(row.status, row.reason, row.message), row.cause.Error()
		}
	}
	return loginFailure(err), fmt.Sprintf("%T", err)
}

// runPassword 三个接口的共同外层。与登录共用同一来源合计，没有装配数据源时不进入办理。
func runPassword[T any](ctx context.Context, s *Platform, action string, run func(*passwords.Store) (*T, error)) (*T, error) {
	return runWeb(webCall{name: "PASSWORD", broken: "PASSWORD_PANIC", action: action, settle: passwordFailure}, func() (*T, error) {
		if err := s.visit(ctx, errLoginSource); err != nil {
			return nil, err
		}
		if s.Database == nil {
			return nil, errPasswordStore
		}
		return run(passwords.New(s.Database, s.auth))
	})
}

// passwordText 缺项和过长的内容不占用次数。
func passwordText(text string, limit int) bool { return text != "" && len(text) <= limit }

// ChangePassword 本人用旧密码改新密码。成功后所有设备都要用新密码重新登录，包括当前这台。
func (s *Platform) ChangePassword(ctx context.Context, in *api.PasswordChangeRequest) (*api.Empty, error) {
	return runPassword(ctx, s, "change", func(store *passwords.Store) (*api.Empty, error) {
		h, err := s.auth.Holder(ctx, token(ctx))
		if err != nil {
			return nil, err
		}
		// 先看新密码合不合规则，再核对旧密码，填错新密码不占旧密码的次数。
		hash, err := s.freshHash(store, in)
		if err != nil {
			return nil, err
		}
		proof, err := s.proveOwner(ctx, h, in.GetOldPassword())
		if err != nil {
			return nil, err
		}
		return &api.Empty{}, store.Change(ctx, passwords.Change{Proof: proof, Hash: hash})
	})
}

// freshHash 检查填写的内容并生成新密码的散列。新密码不能和旧的一样。
func (s *Platform) freshHash(store *passwords.Store, in *api.PasswordChangeRequest) (string, error) {
	if !passwordText(in.GetOldPassword(), passwordCipherLimit) || !passwordText(in.GetNewPassword(), passwordCipherLimit) {
		return "", passwords.ErrInvalid
	}
	if s.auth.SamePassword(in.GetOldPassword(), in.GetNewPassword()) {
		return "", passwords.ErrSame
	}
	return store.Hash(in.GetNewPassword())
}

// proveOwner 核对当前登录本人的旧密码。不对不是登录失效，不能让页面退出登录。
func (s *Platform) proveOwner(ctx context.Context, h identity.Holder, password string) (identity.Proof, error) {
	proof, err := s.prove(ctx, h.TenantID, h.Username, password)
	if errors.Is(err, identity.ErrUnauthenticated) || err == nil && proof.UserID() != h.UserID {
		return identity.Proof{}, errPasswordWrong
	}
	return proof, err
}

// ReadPasswordReset 能不能给这个账号重置，页面照着显示。规则和权限与发凭据相同，只看不改。
func (s *Platform) ReadPasswordReset(ctx context.Context, in *api.PasswordResetTarget) (*api.PasswordResetState, error) {
	return runPassword(ctx, s, "read", func(store *passwords.Store) (*api.PasswordResetState, error) {
		out := &api.PasswordResetState{}
		target := accountTarget{userID: in.GetUserId(), write: true, look: true}
		err := s.resetAccount(ctx, target, func(ctx context.Context, tx *ent.Tx, job passwords.Issue) error {
			refusal, err := blockedReset(store.Check(ctx, tx, job))
			out.Allowed, out.Reason = err == nil && refusal == "", refusal
			return err
		})
		return out, err
	})
}

// blockedReset 因账号本身不能重置的换成原因码，其他错误照常返回。
func blockedReset(err error) (string, error) {
	for _, row := range passwordRefusals {
		if row.status == 409 && errors.Is(err, row.cause) {
			return row.reason, nil
		}
	}
	return "", err
}

// resetAccount 核对管理员和目标账号，再带着办理人执行。
func (s *Platform) resetAccount(ctx context.Context, target accountTarget, run func(context.Context, *ent.Tx, passwords.Issue) error) error {
	m, err := s.accountManager(ctx)
	if err != nil {
		return err
	}
	return s.manageAccount(ctx, m, target, func(ctx context.Context, tx *ent.Tx, a identity.Actor) error {
		who := passwords.Actor{UserID: a.UserID, MemberID: a.MembershipID, Epoch: a.Epoch}
		return run(ctx, tx, passwords.Issue{Tenant: a.TenantID, Book: a.BookID, Who: who, UserID: target.userID})
	})
}

// IssuePasswordReset 管理员当面核对本人后发凭据。凭据只在这一次返回里出现，新密码由本人自己设。
func (s *Platform) IssuePasswordReset(ctx context.Context, in *api.PasswordResetTarget) (*api.PasswordResetTicket, error) {
	return runPassword(ctx, s, "issue", func(store *passwords.Store) (*api.PasswordResetTicket, error) {
		var got passwords.Ticket
		target := accountTarget{userID: in.GetUserId(), write: true}
		err := s.resetAccount(ctx, target, func(ctx context.Context, tx *ent.Tx, job passwords.Issue) (err error) {
			got, err = store.Issue(ctx, tx, job)
			return err
		})
		// 提交没有成功时不交出凭据。
		if err != nil {
			return nil, err
		}
		return &api.PasswordResetTicket{Username: got.Username, Credential: got.Token, ExpiresAt: webTime(got.Expires)}, nil
	})
}

// UsePasswordReset 本人用登录名和凭据设新密码，不用登录，也不返回令牌。
func (s *Platform) UsePasswordReset(ctx context.Context, in *api.PasswordResetUse) (*api.Empty, error) {
	return runPassword(ctx, s, "use", func(store *passwords.Store) (*api.Empty, error) {
		if !passwordText(in.GetUsername(), passwordNameLimit) || !passwordText(in.GetCredential(), passwordTicketLimit) ||
			!passwordText(in.GetNewPassword(), passwordCipherLimit) {
			return nil, passwords.ErrInvalid
		}
		// 先占次数再核对，次数用完时凭据对了也要等。
		if wait, ok := s.gate.Reset(ctx, in.GetUsername()); !ok {
			retryAfter(ctx, wait)
			return nil, errLoginAccount
		}
		err := redeemPassword(ctx, store, in)
		s.settleReset(ctx, in.GetUsername(), err)
		return &api.Empty{}, err
	})
}

// redeemPassword 先生成新密码的散列再查账号。散列最费时间，放在前面就看不出账号在不在。
func redeemPassword(ctx context.Context, store *passwords.Store, in *api.PasswordResetUse) error {
	hash, err := store.Hash(in.GetNewPassword())
	if err != nil {
		return err
	}
	return store.Use(ctx, passwords.Use{Username: in.GetUsername(), Token: in.GetCredential(), Hash: hash})
}

// settleReset 只有凭据不对才算一次错误。新密码不合规则和依赖故障都没有核对凭据，退回次数。
func (s *Platform) settleReset(ctx context.Context, account string, err error) {
	switch {
	case err == nil:
		s.gate.ResetPassed(ctx, account)
	case !errors.Is(err, passwords.ErrTicket):
		s.gate.ResetRefund(ctx, account)
	}
}
