// 令牌表的读写。只存摘要，任何返回都不带摘要。
package agenttoken

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	t "go-wind-admin/app/admin/service/internal/data/ent/hcmagenttoken"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmbook"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
	"go-wind-admin/app/admin/service/internal/identity"
)

// 清单里的状态，含义见接口约定第 3.5 节。
const (
	StatusActive  = "ACTIVE"  // 有效。
	StatusExpired = "EXPIRED" // 已到期。
	StatusRevoked = "REVOKED" // 已撤销。
	StatusInvalid = "INVALID" // 账号、口令或对应的员工变过。
)

// Item 一台已登录的电脑，只供网页显示。
type Item struct {
	ID      int64      // 令牌编号
	Device  string     // 电脑名字
	Channel string     // cli 或 mcp
	Scopes  []string   // 能读哪几项
	Book    string     // 账套名称，没有选时为空
	Created time.Time  // 建立时间
	Expires time.Time  // 到期时间
	Used    *time.Time // 最后使用时间，没用过时为空
	Status  string     // 状态
}

// digest 令牌的校验值。令牌是 32 字节随机数，不需要另加盐。
func digest(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// live 没有到期也没有撤销。
func live(now time.Time) []predicate.HcmAgentToken {
	return []predicate.HcmAgentToken{t.ExpiresAtGT(now), t.RevokedAtIsNil()}
}

// bound 签发时的身份依据与现在完全相同。
func bound(k identity.AgentKey) []predicate.HcmAgentToken {
	person := t.BindingIDIsNil()
	if k.Binding > 0 {
		person = t.BindingID(k.Binding)
	}
	return []predicate.HcmAgentToken{t.TenantID(int64(k.TenantID)), t.UserID(int64(k.UserID)), t.MembershipID(int64(k.MemberID)),
		t.AccountEpoch(k.Epoch), t.CredentialMark(hex.EncodeToString(k.Mark[:])), person}
}

// room 有效的不到五个才能再签发。账号变化后已经失效的不占名额。
func room(ctx context.Context, db *ent.Client, k identity.AgentKey, now time.Time) error {
	n, err := db.HcmAgentToken.Query().Where(live(now)...).Where(bound(k)...).Count(ctx)
	if err == nil && n >= tokenLimit {
		return ErrLimit
	}
	return err
}

// keyOf 还原签发时的身份依据。标记写坏时给出不可能相同的值，按失效处理。
func keyOf(row *ent.HcmAgentToken) identity.AgentKey {
	k := identity.AgentKey{TenantID: uint32(row.TenantID), UserID: uint32(row.UserID), MemberID: uint32(row.MembershipID), Epoch: row.AccountEpoch}
	if row.BindingID != nil {
		k.Binding = *row.BindingID
	}
	mark, err := hex.DecodeString(row.CredentialMark)
	if err == nil && len(mark) == len(k.Mark) {
		copy(k.Mark[:], mark)
	}
	return k
}

// insert 写入新令牌的摘要。到期时间从取回这一刻算起。
func (s *Service) insert(ctx context.Context, tx *ent.Tx, c login, token string) (*ent.HcmAgentToken, error) {
	k, now := c.grant.key, s.Now().UTC()
	q := tx.HcmAgentToken.Create().SetCreatedAt(now).SetTenantID(int64(k.TenantID)).SetUserID(int64(k.UserID)).SetMembershipID(int64(k.MemberID)).
		SetAccountEpoch(k.Epoch).SetCredentialMark(hex.EncodeToString(k.Mark[:])).SetTokenDigest(digest(token)).SetDeviceName(c.device).
		SetChannel(c.channel).SetScopes(c.grant.scopes).SetExpiresAt(now.Add(time.Duration(c.grant.days) * 24 * time.Hour))
	if k.Binding > 0 {
		q.SetBindingID(k.Binding)
	}
	if c.grant.book > 0 {
		q.SetBookID(c.grant.book)
	}
	return q.Save(ctx)
}

// status 先看撤销和到期，再看账号有没有变过。账号不能使用时传入的依据为空值，不会相同。
func status(row *ent.HcmAgentToken, now time.Time, current identity.AgentKey) string {
	switch {
	case row.RevokedAt != nil:
		return StatusRevoked
	case !now.Before(row.ExpiresAt):
		return StatusExpired
	case keyOf(row) != current:
		return StatusInvalid
	}
	return StatusActive
}

// owner 清单属于谁，以及这个人现在的身份依据。
type owner struct {
	tenant uint32            // 企业
	user   uint32            // 账号
	key    identity.AgentKey // 账号不能使用时为空值
}

// list 有效的在前，再按建立时间从新到旧。还没有令牌表时为空。
func (s *Service) list(ctx context.Context, db *ent.Client, who owner) ([]Item, error) {
	if !s.Installed {
		return nil, nil
	}
	rows, err := db.HcmAgentToken.Query().Where(t.TenantID(int64(who.tenant)), t.UserID(int64(who.user))).Order(ent.Desc(t.FieldCreatedAt, t.FieldID)).All(ctx)
	if err != nil {
		return nil, err
	}
	// 账套名称一次取完，不逐行去查。
	names, err := bookNames(ctx, db, rows)
	if err != nil {
		return nil, err
	}
	now, out := s.Now(), make([]Item, 0, len(rows))
	for _, row := range rows {
		out = append(out, itemOf(row, names, status(row, now, who.key)))
	}
	slices.SortStableFunc(out, func(a, b Item) int { return cmp.Compare(rank(a), rank(b)) })
	return out, nil
}

// itemOf 换成清单里的一项，不带摘要和身份依据。
func itemOf(row *ent.HcmAgentToken, names map[int64]string, state string) Item {
	one := Item{ID: row.ID, Device: row.DeviceName, Channel: row.Channel, Scopes: row.Scopes, Created: row.CreatedAt,
		Expires: row.ExpiresAt, Used: row.LastUsedAt, Status: state}
	if row.BookID != nil {
		one.Book = names[*row.BookID]
	}
	return one
}

// rank 有效的排在最前，其余不分先后。
func rank(i Item) int {
	if i.Status == StatusActive {
		return 0
	}
	return 1
}

// bookNames 一次取出清单涉及的账套名称。
func bookNames(ctx context.Context, db *ent.Client, rows []*ent.HcmAgentToken) (map[int64]string, error) {
	ids, out := []int64{}, map[int64]string{}
	for _, row := range rows {
		if row.BookID != nil && !slices.Contains(ids, *row.BookID) {
			ids = append(ids, *row.BookID)
		}
	}
	// 都只选了本人资料时不用查。
	if len(ids) == 0 {
		return out, nil
	}
	books, err := db.HcmBook.Query().Where(hcmbook.TenantID(rows[0].TenantID), hcmbook.IDIn(ids...)).All(ctx)
	for _, b := range books {
		out[b.ID] = b.Name
	}
	return out, err
}

// bookName 一个令牌的账套名称，没有选账套时为空。
func bookName(ctx context.Context, db *ent.Client, row *ent.HcmAgentToken) (string, error) {
	names, err := bookNames(ctx, db, []*ent.HcmAgentToken{row})
	if err != nil || row.BookID == nil {
		return "", err
	}
	return names[*row.BookID], nil
}
