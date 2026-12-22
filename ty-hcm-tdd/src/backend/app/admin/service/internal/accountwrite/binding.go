// 人员关联写入：保留历史区间，换绑在同一办理时刻结束旧段并建立新段。
package accountwrite

import (
	"context"
	"strings"
	"unicode/utf8"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	entViewer "go-wind-admin/pkg/entgo/viewer"
)

// changeBinding 核验正常账号及关联前态，再办理绑定、解绑或换绑。
func changeBinding(ctx context.Context, tx *ent.Tx, in Input, t target) (uint32, error) {
	current, err := loadCurrentBinding(ctx, tx, t.user)
	// 缺失或歧义证据不得降级为无关联。
	if err != nil {
		return 0, err
	}
	// 所有关联前态检查先于任何写入。
	if !bindingStateOK(in, current) {
		return 0, ErrInvalid
	}
	// 写入关联和推进身份代次必须在同一事务内完成。
	if err := writeBinding(ctx, tx, in, current); err != nil {
		return 0, err
	}
	// 失效版本未推进时不可返回办理成功。
	if err = advanceEpoch(ctx, tx, in); err != nil {
		return 0, err
	}
	return in.UserID, nil
}

// loadCurrentBinding 查询账号唯一未结束的关联，没有当前关联属于正常前态。
func loadCurrentBinding(ctx context.Context, tx *ent.Tx, u *ent.User) (*ent.HcmPersonBinding, error) {
	// 非正常账号不能改变人员关联。
	if u.Status == nil || *u.Status != user.StatusNormal {
		return nil, ErrInvalid
	}
	b, err := tx.HcmPersonBinding.Query().Where(hcmpersonbinding.UserID(int64(u.ID)), hcmpersonbinding.EndedAtIsNil()).
		Only(entViewer.NewSystemViewerContext(ctx))
	// 没有当前记录是首次绑定的正常前态。
	if ent.IsNotFound(err) {
		return nil, nil
	}
	return b, err
}

// bindingStateOK 检查首次绑定、解绑和换绑各自要求的关联前态。
func bindingStateOK(in Input, current *ent.HcmPersonBinding) bool {
	switch in.Action {
	case "BIND":
		return current == nil
	case "UNBIND":
		return current != nil
	case "REBIND":
		return current != nil && current.PersonKey != in.PersonKey
	default:
		return false
	}
}

// writeBinding 按动作结束旧段并视需要追加新段。
func writeBinding(ctx context.Context, tx *ent.Tx, in Input, current *ent.HcmPersonBinding) error {
	// 除首次经核准的本人关联外，人员变更必须清退当前和预约权限。
	if in.Admin == (FirstLink{}) {
		if err := revokeAccess(ctx, tx, in); err != nil {
			return err
		}
	}
	// 解绑和换绑均以版本条件结束当前段。
	if current != nil {
		if err := endBinding(ctx, tx, in, current); err != nil {
			return err
		}
	}
	// 纯解绑不建立新的人员关系。
	if in.Action == "UNBIND" {
		return nil
	}
	return newBinding(ctx, tx, in)
}

// endBinding 结束当前有效段并推进该历史行版本。
func endBinding(ctx context.Context, tx *ent.Tx, in Input, current *ent.HcmPersonBinding) error {
	err := tx.HcmPersonBinding.UpdateOneID(current.ID).Where(hcmpersonbinding.VersionEQ(current.Version),
		hcmpersonbinding.EndedAtIsNil()).SetEndedAt(in.At).AddVersion(1).Exec(ctx)
	if ent.IsNotFound(err) {
		return ErrConflict
	}
	return err
}

// newBinding 追加一条从办理时刻起有效的人员关联。
func newBinding(ctx context.Context, tx *ent.Tx, in Input) error {
	binding, err := tx.HcmPersonBinding.Create().SetUserID(int64(in.UserID)).SetPersonKey(in.PersonKey).
		SetEvidenceRef(in.EvidenceRef).SetBoundAt(in.At).Save(ctx)
	// 条件唯一索引冲突表示已有其他当前关联。
	if ent.IsConstraintError(err) {
		return ErrConflict
	}
	// 初始分配绑定到刚写成的真实关联，不能使用外部指定的标识。
	if err != nil || in.Admin == (FirstLink{}) {
		return err
	}
	return in.Admin.attach(ctx, tx, in, binding.ID)
}

// directoryTextOK 与受控人员目录的稳定键和核验记录字段边界一致。
func directoryTextOK(s string) bool {
	return s != "" && strings.TrimSpace(s) == s && utf8.ValidString(s) &&
		!strings.ContainsRune(s, 0) && utf8.RuneCountInString(s) <= 64
}
