// 首次绑定和本人解绑。口令与登录共用同一账号计数，不能成为绕过限速的入口。
package service

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	kerr "github.com/go-kratos/kratos/v2/errors"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/feishu"
	"go-wind-admin/app/admin/service/internal/identity"
)

// bindMiss 绑定时账号或口令不对。没有账号、口令错误、账号停用和其他企业的账号完全相同。
type bindMiss struct {
	left int // 当前绑定页还可以试的次数。
}

// Error 日志只写类别和剩余次数。
func (e *bindMiss) Error() string { return fmt.Sprintf("password left=%d", e.left) }

// reply 剩余次数同时放在附加信息里，页面不用从文字中取数。
func (e *bindMiss) reply() error {
	text := fmt.Sprintf("账号或口令不对。还可以再试 %d 次", e.left)
	if e.left == 0 {
		text = "账号或口令不对。次数已用完，请重新从飞书打开"
	}
	return kerr.New(403, "FEISHU_BIND_REFUSED", text).WithMetadata(map[string]string{"attempts": strconv.Itoa(e.left)})
}

// BindFeishu 用绑定页凭据和 HR 口令绑定，成功后直接登录。飞书编号取自服务器内存，不接受页面提交。
func (s *Platform) BindFeishu(ctx context.Context, in *api.FeishuBindRequest) (*api.FeishuLoginReply, error) {
	return openFeishu(ctx, s, "bind", func() (*api.FeishuLoginReply, error) {
		// 空值和超长内容不占用机会。
		if in.GetUsername() == "" || in.GetPassword() == "" || len(in.GetUsername()) > 256 || len(in.GetPassword()) > 1024 {
			return nil, feishu.ErrInvalid
		}
		openID, left, err := s.Feishu.Attempt(in.GetTicket())
		if err != nil {
			return nil, err
		}
		link, err := s.linkFeishu(ctx, in, openID)
		// 每种失败都先决定凭据是否还能用。
		if err != nil {
			return nil, s.settleBind(ctx, bindTry{ticket: in.GetTicket(), openID: openID, left: left}, err)
		}
		s.Feishu.Void(in.GetTicket())
		return s.signInFeishu(ctx, link)
	})
}

// linkFeishu 先核对口令，再建立绑定。锁内复核期间账号已变化时按账号不可用处理。
func (s *Platform) linkFeishu(ctx context.Context, in *api.FeishuBindRequest, openID string) (feishu.Link, error) {
	proof, err := s.proveFeishu(ctx, in.GetUsername(), in.GetPassword())
	if err != nil {
		return feishu.Link{}, err
	}
	link, err := s.Feishu.Links.Bind(ctx, feishu.Binding{OpenID: openID, UserID: proof.UserID(), Verify: s.verifyProof(proof)})
	switch {
	case errors.Is(err, identity.ErrUnauthenticated):
		return feishu.Link{}, errFeishuAccount
	// 口令已经通过，可以说明占用情况并记下是谁。
	case errors.Is(err, feishu.ErrOccupied):
		s.refuseFeishu(ctx, feishu.Refusal{Action: feishu.ActionBindRefused, Reason: feishu.ReasonOccupied, UserID: proof.UserID(), External: openID})
	case errors.Is(err, feishu.ErrLinked):
		s.refuseFeishu(ctx, feishu.Refusal{Action: feishu.ActionBindRefused, Reason: feishu.ReasonLinked, UserID: proof.UserID(), External: openID})
	}
	return link, err
}

// bindTry 本次提交占用的绑定页凭据。
type bindTry struct {
	ticket string // 凭据原文。
	openID string // 凭据对应的飞书编号。
	left   int    // 扣除本次后的剩余次数。
}

// settleBind 口令不对保留扣除，用完后留记录并作废；飞书编号属于别人时继续试没有意义，也作废；
// 受限和依赖故障没有得出口令结论，退回本次机会。
func (s *Platform) settleBind(ctx context.Context, try bindTry, err error) error {
	switch {
	case errors.Is(err, identity.ErrUnauthenticated):
		if try.left == 0 {
			s.Feishu.Void(try.ticket)
			s.refuseFeishu(ctx, feishu.Refusal{Action: feishu.ActionBindRefused, Reason: feishu.ReasonPassword, External: try.openID})
		}
		return &bindMiss{left: try.left}
	case errors.Is(err, feishu.ErrOccupied):
		s.Feishu.Void(try.ticket)
	// 换一个 HR 账号还可以再试，次数照扣。
	case errors.Is(err, feishu.ErrLinked), errors.Is(err, errFeishuAccount):
	default:
		s.Feishu.Return(try.ticket)
	}
	return err
}

// proveFeishu 只认飞书登录所配置的那家企业的账号。
func (s *Platform) proveFeishu(ctx context.Context, username, password string) (identity.Proof, error) {
	return s.prove(ctx, s.Feishu.TenantID(), username, password)
}

// prove 核对口令，与口令登录共用账号计数。先占次数再核对，其他企业的账号按口令错误处理。
func (s *Platform) prove(ctx context.Context, tenant uint32, username, password string) (identity.Proof, error) {
	if wait, ok := s.gate.Login(ctx, username); !ok {
		retryAfter(ctx, wait)
		return identity.Proof{}, errLoginAccount
	}
	proof, err := s.auth.Prove(ctx, username, password)
	if err == nil && proof.TenantID() != tenant {
		err = identity.ErrUnauthenticated
	}
	s.settleLogin(ctx, username, err)
	// 失败时不交出已核对的账号。
	if err != nil {
		return identity.Proof{}, err
	}
	return proof, nil
}

// verifyProof 在绑定事务的锁内复核同一个人，并取业务记录需要的身份。
func (s *Platform) verifyProof(proof identity.Proof) feishu.Verify {
	return func(ctx context.Context, tx *ent.Tx) (feishu.Actor, error) {
		h, err := s.auth.Recheck(ctx, tx, proof)
		return feishu.Actor{UserID: h.UserID, MemberID: h.MemberID, Epoch: h.Epoch}, err
	}
}

// UnbindFeishu 本人解绑。账号取自当前登录，再输一次口令，防止别人借用已打开的页面解绑。
func (s *Platform) UnbindFeishu(ctx context.Context, in *api.FeishuUnbindRequest) (*api.FeishuUnbindReply, error) {
	return openFeishu(ctx, s, "unbind-self", func() (*api.FeishuUnbindReply, error) {
		h, err := s.auth.Holder(ctx, token(ctx))
		if err != nil {
			return nil, err
		}
		proof, err := s.proveSelf(ctx, h, in.GetPassword())
		if err != nil {
			return nil, err
		}
		// 提交后来自飞书的会话会在下一次请求时失效，口令会话不受影响。
		if err = s.Feishu.Links.Unbind(ctx, h.UserID, s.verifyProof(proof)); err != nil {
			return nil, err
		}
		return &api.FeishuUnbindReply{SignedOut: h.Feishu}, nil
	})
}

// proveSelf 核对当前登录本人的口令。口令不对不是登录失效，不能让页面退出登录。
func (s *Platform) proveSelf(ctx context.Context, h identity.Holder, password string) (identity.Proof, error) {
	// 空值和超长内容不占用次数。
	if password == "" || len(password) > 1024 {
		return identity.Proof{}, feishu.ErrInvalid
	}
	proof, err := s.proveFeishu(ctx, h.Username, password)
	if errors.Is(err, identity.ErrUnauthenticated) || err == nil && proof.UserID() != h.UserID {
		return identity.Proof{}, errFeishuSecret
	}
	return proof, err
}
