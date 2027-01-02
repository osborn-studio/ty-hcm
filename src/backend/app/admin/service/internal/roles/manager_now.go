// 双人核对要先知道此刻有没有别的人能办。资格只有一份，就是管理员接口进门时用的核验，这里不另写条件。
package roles

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"time"

	"go-wind-admin/app/admin/service/internal/adminscope"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmprovision"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
)

// seat 假定某人此刻登录并选中一个账套，只用来核验资格，不产生会话。
type seat int64

// Current 只认假定选中的那个账套。
func (s seat) Current(book int64) bool { return int64(s) == book }

// Revision 没有真实会话，代次固定为零。
func (seat) Revision() uint64 { return 0 }

// AtInitialBook 需要管全部启用账套的入口只能在初始账套办理。没有开通初始账套时没有人能进入。
func (a Actor) AtInitialBook(ctx context.Context, db *ent.Client) (Actor, error) {
	p, err := db.HcmProvision.Query().Where(hcmprovision.TenantID(int64(a.TenantID)), hcmprovision.State("ACTIVE")).Only(ctx)
	if ent.IsNotFound(err) || ent.IsNotSingular(err) {
		return a, ErrForbidden
	}
	// 读取失败不能当作没有开通。
	if err != nil {
		return a, err
	}
	a.BookID, a.RequireShared = p.InitialBookID, true
	return a, nil
}

// ManagersNow 列出此刻登录后能进入同一入口的全部账号，入口由 a 的账套和是否要求管全部账套决定。
// 调用方已持有企业锁，at 是锁内的核验时刻。
func ManagersNow(ctx context.Context, tx *ent.Tx, a Actor, at time.Time) ([]uint32, error) {
	users, err := signable(ctx, tx, a, at)
	if err != nil {
		return nil, err
	}
	members, err := CurrentMembers(ctx, tx.Client(), a.TenantID, users, at)
	if err != nil {
		return nil, err
	}
	var out []uint32
	// 企业的系统管理员只有几位，逐位走进门时的同一个核验，不为省查询另写一份条件。
	for _, user := range users {
		ok, err := a.standIn(user, members[user]).qualified(ctx, tx, at)
		if ok {
			out = append(out, user)
		}
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// signable 此刻管着这个账套、账号和口令都能正常登录的人，还没生效的不算。
func signable(ctx context.Context, tx *ent.Tx, a Actor, at time.Time) ([]uint32, error) {
	rows, err := adminscope.Timeline(ctx, tx.Client(), a.TenantID, at)
	if err != nil {
		return nil, err
	}
	var out []uint32
	book := strconv.FormatInt(a.BookID, 10)
	// 同一账号可能有几段管理时段，只列一次。
	for _, w := range rows {
		if w.Scope == book && !w.Start.After(at) && !slices.Contains(out, w.UserID) {
			out = append(out, w.UserID)
		}
	}
	return out, nil
}

// standIn 换成另一个人来核验，入口的要求保持不变。
func (a Actor) standIn(user, member uint32) Actor {
	return Actor{TenantID: a.TenantID, UserID: user, MembershipID: member, BookID: a.BookID, Admin: true,
		RequireShared: a.RequireShared, SelectionEnabled: a.SelectionEnabled, Choice: seat(a.BookID)}
}

// qualified 没有资格为假。预设被改动、存储故障都报错，由调用方停止办理。
func (a Actor) qualified(ctx context.Context, tx *ent.Tx, at time.Time) (bool, error) {
	// 成员关系缺失或不唯一时登录后也没有管理身份。
	if a.MembershipID == 0 {
		return false, nil
	}
	err := a.verifyAccess(ctx, tx, at)
	if errors.Is(err, ErrForbidden) {
		return false, nil
	}
	return err == nil, err
}

// CurrentMembers 批量取账号此刻在本企业的成员，有歧义时记为零，不退回任意一个成员。
func CurrentMembers(ctx context.Context, db *ent.Client, tenant uint32, ids []uint32, at time.Time) (map[uint32]uint32, error) {
	rows, err := db.Membership.Query().Where(membership.TenantID(tenant), membership.UserIDIn(ids...), membership.StatusEQ(membership.StatusActive),
		membership.DeletedAtIsNil(), membership.Or(membership.StartAtIsNil(), membership.StartAtLTE(at)),
		membership.Or(membership.EndAtIsNil(), membership.EndAtGT(at))).All(ctx)
	// 没有有效成员的账号不出现在结果里，取到的值同样是零。
	byUser := map[uint32]uint32{}
	for _, m := range rows {
		if m.UserID == nil {
			continue
		}
		// 第二条有效成员说明身份不唯一。
		if _, exists := byUser[*m.UserID]; exists {
			byUser[*m.UserID] = 0
		} else {
			byUser[*m.UserID] = m.ID
		}
	}
	return byUser, err
}
