// 本人用管理员当面给的凭据设新密码，不用登录。
package passwords

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"strings"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmaccountepoch"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	// 锁账号和事务沿用账号写入的做法。
	cred "go-wind-admin/app/admin/service/internal/data/ent/usercredential"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// Use 本人用凭据设新密码。
type Use struct {
	Username string // 登录名。
	Token    string // 手里的凭据。
	Hash     string // 新密码的散列。
}

// Use 凭据对得上才写新密码。没有这个人、没发过、不对、过期和已用过返回同一个错误。
func (s *Store) Use(ctx context.Context, in Use) error {
	ctx = viewer.NewSystemViewerContext(ctx)
	in.Token = tidy(in.Token)
	a, err := s.match(ctx, in)
	if err != nil {
		return err
	}
	return roles.AttemptTransaction(ctx, s.db, func(tx *ent.Tx) error { return s.redeem(ctx, tx, a, in) }).Err
}

// tidy 手抄时多出的空格、连字符和小写都认。
func tidy(token string) string {
	return strings.ToUpper(strings.NewReplacer(" ", "", "-", "").Replace(strings.TrimSpace(token)))
}

// match 锁外先比对一次，账号按登录的同一条件找。没有这个人时也照样查三次、比一次，花的时间看不出差别。
func (s *Store) match(ctx context.Context, in Use) (account, error) {
	u, err := orBlank(ctx, s.db.User.Query().Where(user.UsernameEQ(in.Username), user.DeletedAtIsNil(),
		user.StatusEQ(user.StatusNormal), user.TenantIDNotNil()).Only, &ent.User{TenantID: new(uint32)})
	if err != nil {
		return account{}, err
	}
	a := account{tenant: *u.TenantID, user: u.ID, name: in.Username}
	row, err := orBlank(ctx, a.credential(s.db.UserCredential.Query()).Only, &ent.UserCredential{})
	if err != nil {
		return account{}, err
	}
	// 凭据的校验值带着账号代次。
	now, err := orBlank(ctx, s.db.HcmAccountEpoch.Query().Where(hcmaccountepoch.ID(int64(a.user))).Only, &ent.HcmAccountEpoch{})
	if err == nil && !same(row, now, in.Token) {
		err = ErrTicket
	}
	return a, err
}

// orBlank 查一行。没有或不唯一时换成占位的一行，后面的步骤照做，其他错误原样返回。
func orBlank[T any](ctx context.Context, only func(context.Context) (*T, error), blank *T) (*T, error) {
	row, err := only(ctx)
	if ent.IsNotFound(err) || ent.IsNotSingular(err) {
		return blank, nil
	}
	return row, err
}

// same 常量时间比对摘要，没有凭据时和空值比。
func same(row *ent.UserCredential, now *ent.HcmAccountEpoch, token string) bool {
	want := strings.Repeat("-", sha256.Size*2)
	if row.ResetTokenHash != nil {
		want = *row.ResetTokenHash
	}
	return subtle.ConstantTimeCompare([]byte(want), []byte(digest(now, token))) == 1
}

// redeem 锁内重新比对并写新密码。同一张凭据同时用两次时，后到的一方在这里发现已经用过。
func (s *Store) redeem(ctx context.Context, tx *ent.Tx, a account, in Use) error {
	now, err := roles.LockAccount(ctx, tx, a.user)
	if err != nil {
		return err
	}
	at, err := databaseTime(ctx, tx, a.tenant)
	if err != nil {
		return err
	}
	row, err := a.credential(tx.UserCredential.Query()).Where(cred.StatusEQ(cred.StatusUnverified), cred.ResetTokenExpiresAtGT(at)).Only(ctx)
	// 到期的那一刻起就不能用。
	if ent.IsNotFound(err) || err == nil && !same(row, now, in.Token) {
		return ErrTicket
	}
	if err != nil {
		return err
	}
	// 到这里凭据有效，并且没有人能同时改这个账号。
	return s.enable(ctx, tx, a, redeemed{row: row, hash: in.Hash, at: at})
}

// redeemed 锁内核实过的凭据。
type redeemed struct {
	row  *ent.UserCredential // 口令记录。
	hash string              // 新密码的散列。
	at   time.Time           // 使用时间。
}

// enable 写新密码并作废凭据，再按登录的条件核一次账号：停用或锁定的账号不能靠凭据回来。
// 发凭据时已经升过代，这里不再升。
func (s *Store) enable(ctx context.Context, tx *ent.Tx, a account, in redeemed) error {
	err := tx.UserCredential.UpdateOne(in.row).SetCredential(in.hash).SetStatus(cred.StatusEnabled).SetResetTokenUsedAt(in.at).
		ClearResetTokenHash().ClearResetTokenExpiresAt().Exec(ctx)
	if err != nil {
		return err
	}
	// 取得到账号现在的代次和成员，才算能登录。
	k, ok, err := s.auth.AgentKeyOf(ctx, tx.Client(), a.tenant, a.user)
	if err != nil {
		return err
	}
	if !ok {
		return ErrTicket
	}
	return write(ctx, tx, entry{action: ActionUse, tenant: a.tenant, who: Actor{UserID: a.user, MemberID: k.MemberID, Epoch: k.Epoch},
		detail: detail{UserID: a.user, ExpiresAt: in.row.ResetTokenExpiresAt.UTC().Format(time.RFC3339)}})
}
