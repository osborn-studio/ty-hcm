// 绑定和解绑。先锁账号代次行，再复核本人，最后在同一事务改绑定并写业务记录。
package feishu

import (
	"context"
	"errors"
	"slices"
	"time"

	"entgo.io/ent/dialect/sql/sqlgraph"
	"go-wind-admin/app/admin/service/internal/data/ent"
	// 绑定只占用平台凭据表，不改变账号、角色和代次。
	cred "go-wind-admin/app/admin/service/internal/data/ent/usercredential"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// 绑定和解绑的业务拒绝。
var (
	ErrOccupied = errors.New("occupied") // 飞书编号已绑定其他 HR 账号。
	ErrLinked   = errors.New("linked")   // HR 账号已绑定其他飞书编号。
	ErrUnlinked = errors.New("unlinked") // 账号没有绑定。
	ErrChanged  = errors.New("changed")  // 绑定与页面看到的不一致。
)

// errHeld 唯一限制冲突。PostgreSQL 此时已中止事务，占用者要另外查。
var errHeld = errors.New("held")

// Verify 在锁内复核办理人，返回写进业务记录的身份。
type Verify func(context.Context, *ent.Tx) (Actor, error)

// Binding 一次绑定。
type Binding struct {
	OpenID string // 已向飞书核实的编号。
	UserID uint32 // 口令已核对的 HR 账号。
	Verify Verify // 锁内复核。
}

// Bind 建立绑定。同一人重复提交返回原绑定，不新增记录。
func (s *Links) Bind(ctx context.Context, b Binding) (Link, error) {
	ctx = viewer.NewSystemViewerContext(ctx)
	var out Link
	got := roles.AttemptTransaction(ctx, s.db, func(tx *ent.Tx) (err error) {
		out, err = s.attach(ctx, tx, b)
		return err
	})
	// 两台设备同时绑定时，后到的一方在这里得知结果。
	if errors.Is(got.Err, errHeld) {
		return s.held(ctx, b)
	}
	if got.Err != nil {
		return Link{}, got.Err
	}
	return out, nil
}

// attach 锁内复核并写入绑定和业务记录。
func (s *Links) attach(ctx context.Context, tx *ent.Tx, b Binding) (Link, error) {
	who, err := verifyLocked(ctx, tx, b.UserID, b.Verify)
	if err != nil {
		return Link{}, err
	}
	old, err := tx.UserCredential.Query().Where(s.active()...).Where(cred.UserIDEQ(b.UserID)).Only(ctx)
	// 已有绑定时只有同一个飞书编号可以继续。
	if err == nil {
		return sameLink(old, b.OpenID)
	}
	if !ent.IsNotFound(err) {
		return Link{}, err
	}
	row, err := s.insert(ctx, tx, b)
	if err != nil {
		return Link{}, err
	}
	e := entry{action: ActionBind, object: objectKey(b.UserID), who: who,
		detail: detail{UserID: b.UserID, Links: []removed{{ID: row.ID, Provider: s.provider, External: Digest(b.OpenID)}}}}
	return Link{ID: row.ID, UserID: b.UserID}, s.write(ctx, tx, e)
}

// sameLink 账号已有绑定时，只认同一个飞书编号。
func sameLink(row *ent.UserCredential, openID string) (Link, error) {
	if row.ProviderAccountID == nil || *row.ProviderAccountID != openID {
		return Link{}, ErrLinked
	}
	return Link{ID: row.ID, UserID: *row.UserID}, nil
}

// insert 写绑定记录。不保存飞书令牌；不是主凭据，激活流程不会把它当成口令。
// 创建时间在数据库里没有默认值，要显式写，用户管理按它显示绑定时间。
func (s *Links) insert(ctx context.Context, tx *ent.Tx, b Binding) (*ent.UserCredential, error) {
	row, err := tx.UserCredential.Create().SetTenantID(s.tenant).SetUserID(b.UserID).SetIdentityType(cred.IdentityTypeEnterpriseSso).
		SetCredentialType(cred.CredentialTypeSsoToken).SetProvider(s.provider).SetProviderAccountID(b.OpenID).SetIdentifier(b.OpenID).
		SetIsPrimary(false).SetStatus(cred.StatusEnabled).SetCreatedAt(time.Now().UTC()).Save(ctx)
	// 只有唯一限制说明编号已被占用，其他错误按故障处理。
	if sqlgraph.IsUniqueConstraintError(err) {
		return nil, errHeld
	}
	return row, err
}

// held 读出占用者：是本人就继续登录，是别人或已停用的记录就拒绝。
func (s *Links) held(ctx context.Context, b Binding) (Link, error) {
	link, found, err := s.Find(ctx, b.OpenID)
	if err != nil {
		return Link{}, err
	}
	if !found || link.UserID != b.UserID {
		return Link{}, ErrOccupied
	}
	return link, nil
}

// verifyLocked 先排他锁住账号代次行，与签发、停用和另一次绑定互斥，再复核办理人。
func verifyLocked(ctx context.Context, tx *ent.Tx, userID uint32, verify Verify) (Actor, error) {
	if _, err := roles.LockAccount(ctx, tx, userID); err != nil {
		return Actor{}, err
	}
	return verify(ctx, tx)
}

// Unbind 本人解绑。锁内复核本人，绑定和业务记录一起提交。不推进账号代次，待入职单不受影响。
func (s *Links) Unbind(ctx context.Context, userID uint32, verify Verify) error {
	ctx = viewer.NewSystemViewerContext(ctx)
	return roles.AttemptTransaction(ctx, s.db, func(tx *ent.Tx) error {
		who, err := verifyLocked(ctx, tx, userID, verify)
		if err != nil {
			return err
		}
		return s.Remove(ctx, tx, Removal{Action: ActionUnbindSelf, Who: who, UserID: userID})
	}).Err
}

// Removal 一次解绑。
type Removal struct {
	Action string // 动作名。
	Who    Actor  // 办理人。
	UserID uint32 // 被解绑的账号。
	LinkID uint32 // 管理员页面看到的绑定，本人解绑为零。
	BookID int64  // 管理员当时所在账套。
	Reason string // 管理员填写的原因。
}

// Remove 在调用方事务内解绑，调用方须已锁住账号代次行并核对权限。
// 更换过应用时旧应用的绑定一并解除，避免换回旧应用后又能登录。
func (s *Links) Remove(ctx context.Context, tx *ent.Tx, r Removal) error {
	ctx = viewer.NewSystemViewerContext(ctx)
	rows, err := s.owned(ctx, tx, r)
	if err != nil {
		return err
	}
	links, err := detach(ctx, tx, rows)
	if err != nil {
		return err
	}
	return s.write(ctx, tx, entry{action: r.Action, object: objectKey(r.UserID), book: r.BookID, who: r.Who,
		detail: detail{UserID: r.UserID, Links: links, Reason: r.Reason}})
}

// owned 取账号的全部有效飞书绑定，并核对管理员看到的那一条仍在其中。
func (s *Links) owned(ctx context.Context, tx *ent.Tx, r Removal) ([]*ent.UserCredential, error) {
	rows, err := tx.UserCredential.Query().Where(cred.TenantIDEQ(s.tenant), cred.UserIDEQ(r.UserID), cred.ProviderHasPrefix(providerPrefix),
		cred.IdentityTypeEQ(cred.IdentityTypeEnterpriseSso), cred.CredentialTypeEQ(cred.CredentialTypeSsoToken),
		cred.StatusEQ(cred.StatusEnabled), cred.DeletedAtIsNil()).Order(ent.Asc(cred.FieldID)).All(ctx)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, ErrUnlinked
	}
	// 页面打开后本人已经换绑时，不能误解新的绑定。
	if r.LinkID > 0 && !slices.ContainsFunc(rows, func(c *ent.UserCredential) bool { return c.ID == r.LinkID }) {
		return nil, ErrChanged
	}
	return rows, nil
}

// detach 标记已解除并清空外部编号。两条唯一限制都不看删除时间，不清空就无法再次绑定。
func detach(ctx context.Context, tx *ent.Tx, rows []*ent.UserCredential) ([]removed, error) {
	links := make([]removed, 0, len(rows))
	for _, row := range rows {
		item := removed{ID: row.ID, Provider: *row.Provider}
		if row.ProviderAccountID != nil {
			item.External = Digest(*row.ProviderAccountID)
		}
		// 原编号只在业务记录里留摘要。
		err := tx.UserCredential.UpdateOneID(row.ID).SetStatus(cred.StatusRemoved).SetDeletedAt(time.Now().UTC()).
			ClearProviderAccountID().ClearIdentifier().Exec(ctx)
		if err != nil {
			return nil, err
		}
		links = append(links, item)
	}
	return links, nil
}

// Bound 账号在当前应用下的绑定，供用户管理查看。
type Bound struct {
	Link            // 绑定定位信息。
	At   *time.Time // 绑定时间。
}

// View 在调用方事务内读当前绑定，没有绑定时第二个返回值为假。
func (s *Links) View(ctx context.Context, tx *ent.Tx, userID uint32) (Bound, bool, error) {
	row, err := tx.UserCredential.Query().Where(s.active()...).Where(cred.UserIDEQ(userID)).Only(viewer.NewSystemViewerContext(ctx))
	if ent.IsNotFound(err) {
		return Bound{}, false, nil
	}
	if err != nil {
		return Bound{}, false, err
	}
	return Bound{Link: Link{ID: row.ID, UserID: userID}, At: row.CreatedAt}, true, nil
}
