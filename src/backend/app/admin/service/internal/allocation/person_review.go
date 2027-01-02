// 账号和员工档案的对应与新授权待核使用同一套双人核对规则。规则只在本包写一份，这里开放给档案对应使用。
package allocation

import (
	"context"
	"errors"
	"slices"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
)

// PersonReview 当前办理人的核对身份，只在本次事务内有效。
type PersonReview struct {
	op  *operation // 办理人的事务和授权目录
	key string     // 办理人本人的人员标识，身份不明时为空
}

// NewPersonReview 本人身份以授权目录登记为准，已经对上的人员必须与登记相同，不同时按身份不明处理。
func NewPersonReview(ctx context.Context, e roles.Editor) (PersonReview, error) {
	cat, err := scopecatalog.Load(e.Actor.TenantID, e.Actor.BookID)
	if err != nil {
		return PersonReview{}, err
	}
	x := &operation{ctx: ctx, tx: e.Tx, actor: e.Actor, guard: e.Guard}
	x.now, x.catalog = e.Now, cat
	r := PersonReview{op: x}
	r.key, err = x.known(e.Actor.UserID)
	return r, err
}

// known 一个账号此刻的核对身份，办理人和别的核对人用同一条规则。身份矛盾不是存储故障，按身份不明返回空。
func (x *operation) known(user uint32) (string, error) {
	one := *x
	one.actor.UserID = user
	key := x.catalog.ManagerKey(user)
	err := one.managerBinding(key)
	if errors.Is(err, roles.ErrForbidden) {
		return "", nil
	}
	return key, err
}

// OtherReviewer 除办理人和目标账号外，此刻有没有人能在核对接口核对账号对应。资格和身份都用核对接口的同一份判断。
func OtherReviewer(ctx context.Context, e roles.Editor, target uint32) (bool, error) {
	a, err := e.Actor.AtInitialBook(ctx, e.Tx.Client())
	// 没有初始账套时核对接口对谁都不开放。
	if errors.Is(err, roles.ErrForbidden) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	e.Actor = a
	r, err := NewPersonReview(ctx, e)
	if err != nil {
		return false, err
	}
	all, err := r.op.reviewers()
	// 办理人自己的身份即使不明，也不因此放宽，只看别人能不能核对。
	own := r.ManagerKey(a.UserID)
	return slices.ContainsFunc(all, func(v reviewer) bool {
		return v.user != a.UserID && v.user != target && v.key != own
	}), err
}

// reviewer 一位此刻能进入核对入口、身份已知的管理员。
type reviewer struct {
	user uint32 // 账号
	key  string // 人员标识，只供比对，不返回页面
}

// reviewers 列出能进入当前入口并且身份已知的全部管理员，本人档案已合并或停用的不算。
func (x *operation) reviewers() ([]reviewer, error) {
	users, err := roles.ManagersNow(x.ctx, x.tx, x.actor, x.now)
	if err != nil {
		return nil, err
	}
	var out []reviewer
	// 管理员只有几位，逐位使用与本人办理时相同的身份核对。
	for _, user := range users {
		key, err := x.fit(user)
		if err != nil {
			return nil, err
		}
		if key != "" {
			out = append(out, reviewer{user, key})
		}
	}
	return out, nil
}

// fit 可以用来核对的身份。合并过或停用的档案要先换成保留的身份，核对接口同样拒绝，这里返回空。
func (x *operation) fit(user uint32) (string, error) {
	key, err := x.known(user)
	if err != nil || key == "" {
		return "", err
	}
	err = x.settled(key)
	if errors.Is(err, roles.ErrForbidden) {
		return "", nil
	}
	return key, err
}

// Key 办理人本人的人员标识，只供服务端比对，不得返回页面。
func (r PersonReview) Key() string { return r.key }

// ManagerKey 授权目录里某个账号登记的人员标识。
func (r PersonReview) ManagerKey(user uint32) string { return r.op.catalog.ManagerKey(user) }

// Offerer 还原受理记录里的提交人身份代次。
func (r PersonReview) Offerer(offer *ent.HcmCommand) (roles.Actor, error) {
	first := r.op.actor
	err := readPrincipal(offer.ActorKey, &first)
	return first, err
}

// Confirm 提交人仍须是独立的自然人并保有管理资格，换号、换绑或撤权后要重新申请。
func (r PersonReview) Confirm(offer *ent.HcmCommand) error {
	first, err := r.Offerer(offer)
	if err != nil {
		return err
	}
	err = sourceCommand{operation: r.op}.reviewOffer(first, offer.ResultRef)
	// 账号已经不存在与失去资格同样处理。
	if ent.IsNotFound(err) {
		return roles.ErrForbidden
	}
	return err
}
