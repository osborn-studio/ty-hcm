// 管理员当面发重置凭据。只有正常使用、没有离职的账号可以重置。
package passwords

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/adminscope"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	cred "go-wind-admin/app/admin/service/internal/data/ent/usercredential"
	// 离职和入职单的判断沿用本人入口的规则。
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/pkg/entgo/viewer"
)

// ticketLife 凭据有效期，与首次激活相同。
const ticketLife = 24 * time.Hour

// Issue 一次发凭据。调用方已经在账号锁内核过管理员的权限和范围。
type Issue struct {
	Tenant uint32 // 企业。
	Book   int64  // 管理员所在账套。
	Who    Actor  // 管理员。
	UserID uint32 // 要重置的账号。
}

// Ticket 一张重置凭据，原文只在发出时返回这一次。
type Ticket struct {
	Username string    // 本人的登录名。
	Token    string    // 凭据原文。
	Expires  time.Time // 到期时间。
}

// Issue 发凭据。旧登录和旧密码马上作废：账号可能被盗，等本人用掉凭据才停，盗用的人还能继续用。
func (s *Store) Issue(ctx context.Context, tx *ent.Tx, in Issue) (Ticket, error) {
	// 权限已经核过，下面按系统身份读写。
	ctx = viewer.NewSystemViewerContext(ctx)
	a, at, err := in.allowed(ctx, tx)
	if err != nil {
		return Ticket{}, err
	}
	return in.issue(ctx, tx, a, at)
}

// Check 能不能给这个账号重置，与发凭据同一规则，只看不改。
func (s *Store) Check(ctx context.Context, tx *ent.Tx, in Issue) error {
	_, _, err := in.allowed(viewer.NewSystemViewerContext(ctx), tx)
	return err
}

// allowed 自己、停用、离职和系统管理员都不能重置。返回账号和核对的时刻。
func (in Issue) allowed(ctx context.Context, tx *ent.Tx) (account, time.Time, error) {
	if in.UserID == in.Who.UserID {
		return account{}, time.Time{}, ErrSelf
	}
	at, err := databaseTime(ctx, tx, in.Tenant)
	if err != nil {
		return account{}, at, err
	}
	a, err := in.target(ctx, tx, at)
	if err != nil {
		return a, at, err
	}
	// 两位管理员要互相核对，一个人不能拿到另一位的登录。已预约和口令还没设好的管理员也算。
	admin, err := adminscope.Holder{Tenant: in.Tenant, User: in.UserID, At: at}.Manages(ctx, tx.Client())
	if err == nil && admin {
		err = ErrAdmin
	}
	return a, at, err
}

// target 只有正常使用的账号可以重置，停用和已离职的分别说明。待激活的账号走首次激活。
func (in Issue) target(ctx context.Context, tx *ent.Tx, at time.Time) (account, error) {
	u, err := tx.User.Query().Where(user.ID(in.UserID), user.TenantID(in.Tenant), user.DeletedAtIsNil(), user.UsernameNotNil(),
		user.StatusNEQ(user.StatusPending)).Only(ctx)
	if ent.IsNotFound(err) {
		return account{}, ErrMissing
	}
	if err != nil {
		return account{}, err
	}
	// 停用的要先启用，不能靠重置恢复。
	if *u.Status != user.StatusNormal {
		return account{}, ErrDisabled
	}
	gone, err := in.departed(ctx, tx, at)
	if err == nil && gone {
		err = ErrDeparted
	}
	return account{tenant: in.Tenant, user: u.ID, name: *u.Username}, err
}

// departed 工作都已截止，也没有能接着办的入职单。离职后又要重新入职的人仍可以重置。
func (in Issue) departed(ctx context.Context, tx *ent.Tx, at time.Time) (bool, error) {
	ended, err := data.AccountWorks{Tenant: int64(in.Tenant), User: int64(in.UserID), At: at}.Ended(ctx, tx)
	if err != nil || !ended {
		return false, err
	}
	rows, err := tx.HcmPerEntryAccess.Query().Where(e.TenantID(int64(in.Tenant)), e.UserID(int64(in.UserID)),
		e.StateNotIn("INVALID", "CANCELLED"), e.Or(e.ExpiresAtIsNil(), e.ExpiresAtGT(at))).Select(e.FieldCaseID).All(ctx)
	if err != nil || len(rows) == 0 {
		return err == nil, err
	}
	ids := map[int64]bool{}
	for _, r := range rows {
		ids[r.CaseID] = true
	}
	// 工作已经截止的入职单不算待办，与本人看到的清单一致。
	return in.allClosed(ctx, tx, ids, at)
}

// allClosed 这些入职单对应的工作是否都已截止。
func (in Issue) allClosed(ctx context.Context, tx *ent.Tx, ids map[int64]bool, at time.Time) (bool, error) {
	list := make([]int64, 0, len(ids))
	for id := range ids {
		list = append(list, id)
	}
	closed, err := identity.EntryCut{Tenant: int64(in.Tenant), At: at}.Ended(ctx, tx.Client(), list)
	return err == nil && len(closed) == len(ids), err
}

// issue 先结束登录再换凭据，新凭据认升代以后的代次。
func (in Issue) issue(ctx context.Context, tx *ent.Tx, a account, at time.Time) (Ticket, error) {
	row, err := a.credential(tx.UserCredential.Query()).Only(ctx)
	if ent.IsNotFound(err) {
		return Ticket{}, ErrMissing
	}
	if err != nil {
		return Ticket{}, err
	}
	if err = a.endLogins(ctx, tx, at); err != nil {
		return Ticket{}, err
	}
	// 原文只交给这一次返回，库里只存摘要。
	out := Ticket{Username: a.name, Token: rand.Text(), Expires: at.Add(ticketLife).UTC().Truncate(time.Second)}
	if err = out.save(ctx, tx, row); err != nil {
		return Ticket{}, err
	}
	return out, write(ctx, tx, entry{action: ActionIssue, tenant: in.Tenant, book: in.Book, who: in.Who,
		detail: detail{UserID: a.user, ExpiresAt: out.Expires.Format(time.RFC3339)}})
}

// save 清掉旧密码，只存新凭据的摘要。重发时旧凭据被覆盖。
func (t Ticket) save(ctx context.Context, tx *ent.Tx, row *ent.UserCredential) error {
	now, err := tx.HcmAccountEpoch.Get(ctx, int64(*row.UserID))
	if err != nil {
		return err
	}
	return tx.UserCredential.UpdateOne(row).ClearCredential().SetStatus(cred.StatusUnverified).SetResetTokenHash(digest(now, t.Token)).
		SetResetTokenExpiresAt(t.Expires).ClearResetTokenUsedAt().Exec(ctx)
}

// digest 凭据的校验值，带上账号和代次，之后的停用、启用、改密码和重发都会让这张凭据对不上。
// 凭据是 130 位随机数，不需要另加盐。
func digest(epoch *ent.HcmAccountEpoch, token string) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("password-reset/%d/%d/%s", epoch.ID, epoch.Version, token)))
	return hex.EncodeToString(sum[:])
}
