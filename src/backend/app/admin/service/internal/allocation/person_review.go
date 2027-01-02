// 账号和员工档案的对应与新授权待核使用同一套双人核对规则。规则只在本包写一份，这里开放给档案对应使用。
package allocation

import (
	"context"
	"errors"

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
	r := PersonReview{op: x, key: cat.ManagerKey(e.Actor.UserID)}
	// 身份矛盾不是存储故障，由调用方按不能核对处理。
	if err = x.managerBinding(r.key); errors.Is(err, roles.ErrForbidden) {
		r.key, err = "", nil
	}
	return r, err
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
