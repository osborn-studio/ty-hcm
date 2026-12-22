// Holo 用户维护沿用本项目的开户和口令通道，复用平台多成员关系模型。
package directory

import (
	"context"
	"errors"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	api "go-wind-admin/api/gen/go/identity/service/v1"
	// 开户复用平台用户模块。
	"go-wind-admin/app/admin/service/internal/accountwrite"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
)

// userEdit 将认证上下文和当前用户关系限于本次事务。
type userEdit struct {
	*Operation                    // 掩码、企业、操作者和输入值
	primary    uint32             // 本次平台岗位关系核准的主岗
	current    *api.DirectoryItem // 当前数据库中的资料与关联
	member     uint32             // 对应平台成员编号
	at         time.Time          // 办理时刻
}

// saveUser 完成基本资料及三类成员关联，提交由上层控制。
func saveUser(ctx context.Context, tx *ent.Tx, op *Operation) (uint32, error) {
	if err := userInput(op); err != nil {
		return 0, err
	}
	e := userEdit{Operation: op, at: op.At}
	if e.at.IsZero() {
		e.at = time.Now().UTC()
	}
	if err := e.load(ctx, tx); err != nil {
		return 0, err
	}
	if err := e.authorizeProfile(ctx, tx); err != nil {
		return 0, err
	}
	// 授权通过后在同一事务落库。
	if err := e.saveProfile(ctx, tx); err != nil {
		return 0, err
	}
	if err := e.updateLinks(ctx, tx); err != nil {
		return 0, err
	}
	return e.current.Id, nil
}

// authorizeProfile 先合回未修改的受管关系，再按同一目录规则核准差量。
func (e *userEdit) authorizeProfile(ctx context.Context, tx *ent.Tx) error {
	if err := e.preserveAssignments(ctx, tx); err != nil {
		return err
	}
	return e.authorize(ctx, tx.Client())
}

// userInput 与登录开户约定一致，仅校验本次提交的字段。
func userInput(op *Operation) error {
	d := op.Data
	if err := op.checkBookFields(); err != nil {
		return err
	}
	if op.Has("realname") && (d.Realname == "" || strings.TrimSpace(d.Realname) != d.Realname || utf8.RuneCountInString(d.Realname) > 64) {
		return ErrInvalid
	}
	if op.ID == 0 && d.Status == "" {
		d.Status = "NORMAL"
	}
	if op.Has("status") && d.Status != "NORMAL" && d.Status != "DISABLED" {
		return ErrInvalid
	}
	return userContact(op)
}

// userContact 校验可选的用户联系方式。
func userContact(op *Operation) error {
	d := op.Data
	if op.Has("phone") && (len(d.Phone) > 255 || strings.TrimSpace(d.Phone) != d.Phone) {
		return ErrInvalid
	}
	if op.Has("email") && d.Email != "" {
		addr, err := mail.ParseAddress(d.Email)
		if err != nil || addr.Address != d.Email || len(d.Email) > 320 {
			return ErrInvalid
		}
	}
	return nil
}

// load 按稳定编号定位用户和当前有效成员，不存在的编辑对象禁止隐式创建。
func (e *userEdit) load(ctx context.Context, tx *ent.Tx) error {
	if e.ID == 0 {
		uid, err := e.onboard(ctx, tx)
		if err != nil {
			return err
		}
		e.current = &api.DirectoryItem{Id: uid, Status: "NORMAL"}
	} else {
		// 编辑时仅查询当前租户账号。
		r, err := tx.User.Query().Where(user.TenantID(e.TenantID), user.ID(e.ID), user.DeletedAtIsNil()).Only(ctx)
		if ent.IsNotFound(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		e.current = userItems([]*ent.User{r})[0]
	}
	return e.loadLinks(ctx, tx.Client())
}

// onboard 复用已有平台凭据、账号版本和主成员写入，不另建登录路径。
func (e *userEdit) onboard(ctx context.Context, tx *ent.Tx) (uint32, error) {
	id, err := accountwrite.Apply(ctx, tx, accountwrite.Input{Action: "CREATE", TenantID: e.TenantID, At: e.at,
		Username: e.Data.Username, Realname: e.Data.Realname, PasswordHash: e.PasswordHash})
	switch {
	case errors.Is(err, accountwrite.ErrConflict):
		return 0, ErrConflict
	case errors.Is(err, accountwrite.ErrForbidden):
		return 0, ErrForbidden
	case errors.Is(err, accountwrite.ErrInvalid):
		return 0, ErrInvalid
	}
	return id, err
}

// loadLinks 使用当前有效的用户归属，补全未传字段。
func (e *userEdit) loadLinks(ctx context.Context, db *ent.Client) error {
	mid, err := activeMembers(db, e.TenantID).Where(membership.UserID(e.current.Id)).OnlyID(ctx)
	if ent.IsNotFound(err) {
		return ErrForbidden
	}
	if err != nil {
		return err
	}
	e.member = mid
	if e.ID == 0 {
		return nil
	}
	// 使用和列表一致的有效期判断。
	batch := memberBatch{tenant: e.TenantID, ids: []uint32{mid}, users: map[uint32]*api.DirectoryItem{mid: e.current}}
	return batch.populate(ctx, db)
}

// saveProfile 使用独立用户编号，禁止修改登录名与口令。
func (e *userEdit) saveProfile(ctx context.Context, tx *ent.Tx) error {
	change := tx.User.UpdateOneID(e.current.Id).SetUpdatedBy(e.ActorID).SetUpdatedAt(e.at)
	if e.Has("realname") {
		change.SetRealname(e.Data.Realname)
	}
	e.setContact(change)
	// 启停时更新现有登录版本，防止旧会话在重新启用时重新生效。
	if e.Has("status") && e.current.Status != e.Data.Status {
		change.SetStatus(user.Status(e.Data.Status))
		if err := tx.HcmAccountEpoch.UpdateOneID(int64(e.current.Id)).AddVersion(1).SetInvalidatedAt(e.at).Exec(ctx); err != nil {
			return err
		}
	}
	return change.Exec(ctx)
}

// setContact 允许用户主动清空联系方式，不触碰掩码外的值。
func (e *userEdit) setContact(change *ent.UserUpdateOne) {
	// 选账版用户备注复用账号说明，未提交时保留原值。
	if e.bookUser() && e.Has("description") {
		if e.Data.Description == "" {
			change.ClearDescription()
		} else {
			change.SetDescription(e.Data.Description)
		}
	}
	// 联系方式独立保存，避免空掩码覆盖原值。
	if e.Has("phone") {
		change.SetMobile(e.Data.Phone)
	}
	if e.Has("email") {
		if e.Data.Email == "" {
			change.ClearEmail()
		} else {
			change.SetEmail(e.Data.Email)
		}
	}
}
