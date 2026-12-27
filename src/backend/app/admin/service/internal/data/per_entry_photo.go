// 本人入口只可启动自己当前照片的本机识别，人工核实沿用独立的办理权限。
package data

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"time"
)

// Recognition 使用实际装配的版本，不接受任务自行选取引擎。
func (m EntryMaterials) Recognition(engine string) RecognitionRepo {
	r := RecognitionRepo{Store: m.Store, Lease: time.Minute}
	r.Guard = func(ctx context.Context, tx *ent.Tx, q RecognitionAccess) (RecognitionTarget, error) {
		if q.Job.Engine != engine || q.Action != "CLAIM" && q.Action != "PHOTO" && q.Action != "FINISH" {
			return RecognitionTarget{}, roles.ErrForbidden
		}
		return m.photoTarget(ctx, tx, q.Job)
	}
	// 已经由 0022 锁定本件与当前业务身份，禁止复用为其他查看用途。
	r.Store.Authorize = func(_ context.Context, _ *ent.Tx, q SecretRead) (string, error) {
		s := m.Write.Session
		if q.Purpose != "RECOGNITION" || q.Ref.Item != "ASSET" || q.Ref.Tenant != int64(s.Tenant) || q.Book != s.Book || q.User != int64(s.User) || q.Binding != s.Binding {
			return "", roles.ErrForbidden
		}
		return sumText([]byte(m.UploadTarget() + "/" + q.Ref.UID + "/" + q.Scope)), nil
	}
	return r
}

// photoTarget 以当前业务日、实际字段与本人账号构造 0022 的核验依据。
func (m EntryMaterials) photoTarget(ctx context.Context, tx *ent.Tx, j per.PhotoRequest) (RecognitionTarget, error) {
	f, err := m.load(ctx, tx)
	if err != nil || f.row.EffectiveOn == nil {
		return RecognitionTarget{}, roles.ErrForbidden
	}
	now, err := CurrentPhoto(f.row, j.Field, f.row.EffectiveOn.Format(time.DateOnly), j.Engine)
	if err != nil || now != j {
		return RecognitionTarget{}, roles.ErrConflict
	}
	v, err := ComparisonTarget(ctx, tx, f.row, j)
	if err != nil {
		return RecognitionTarget{}, err
	}
	key := "identity.photo"
	if v.Asset.Category == "BANK_CARD" {
		key = "bank.photo"
	}
	if !f.CanEdit(key) {
		return RecognitionTarget{}, roles.ErrForbidden
	}
	s := m.Write.Session
	v.User, v.Member, v.Binding, v.Actor = int64(s.User), int64(s.Member), s.Binding, f.actor
	v.Target.Start = f.row.EffectiveOn.Format(time.DateOnly)
	return v, nil
}
