// 详情以现行资料版及该工作独立用途为准，核准换卡后旧版不可回退。
package data

import (
	"context"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperprofile"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/roles"
)

// DailyCard 限定本企业、本人员和获准工作的现行工资卡。
func (r SecretRepo) DailyCard(ctx context.Context, tx *ent.Tx, j *ent.HcmPerEmployment) ([]byte, error) {
	d, _, err := r.dailyProfile(ctx, tx, j, "CARD")
	if err != nil || d.row == nil {
		return nil, err
	}
	return r.Keys.verify(d.row)
}

// DailyDocumentRead 受控详情按本工作、本人绑定和字段权限留痕。
type DailyDocumentRead struct {
	Job     *ent.HcmPerEmployment // 已获权工作
	Binding int64                 // 当前操作者绑定
	Scope   string                // 本次查询和字段范围摘要
}

// DailyDocument 复核使用期限并在同笔详情事务中记录查阅，未留痕不能交付。
func (r SecretRepo) DailyDocument(ctx context.Context, tx *ent.Tx, q DailyDocumentRead) ([]byte, error) {
	return r.dailyValue(ctx, tx, q, "ID")
}

// DailyPhone 手机沿用原件的用途核对与同事务查阅记录。
func (r SecretRepo) DailyPhone(ctx context.Context, tx *ent.Tx, q DailyDocumentRead) ([]byte, error) {
	return r.dailyValue(ctx, tx, q, "PHONE")
}

// dailyValue 只读取已授权字段对应的本工作现值。
func (r SecretRepo) dailyValue(ctx context.Context, tx *ent.Tx, q DailyDocumentRead, field string) ([]byte, error) {
	if r.Keys == nil || q.Job == nil || int64(r.Session.TenantID) != q.Job.TenantID || r.Session.UserID == 0 || q.Binding <= 0 || !digestCode.MatchString(q.Scope) {
		return nil, roles.ErrForbidden
	}
	d, use, err := r.dailyProfile(ctx, tx, q.Job, field)
	if err != nil || d.row == nil {
		return nil, err
	}
	// 沿用本事务内已核对的用途，统一写入名册查阅审计。
	d.request.User, d.request.Binding, d.request.Purpose = int64(r.Session.UserID), q.Binding, "DETAIL"
	d.scope = q.Scope
	return r.rosterValue(ctx, tx, d, use)
}

// dailyProfile 按真实工作及现行资料版定位密文，不跨公司拼接用途。
func (r SecretRepo) dailyProfile(ctx context.Context, tx *ent.Tx, j *ent.HcmPerEmployment, field string) (delivery, *ent.HcmPerRetention, error) {
	v, err := tx.HcmPerProfile.Query().Where(p.TenantID(j.TenantID), p.PersonID(j.PersonID), p.FieldCode(field), p.ActiveUntilIsNil()).ForShare().Only(ctx)
	if ent.IsNotFound(err) {
		return delivery{}, nil, nil
	}
	if err != nil || v.SecretID == nil {
		return delivery{}, nil, roles.ErrConflict
	}
	row, err := dailySecret(ctx, tx, v)
	if err != nil || row == nil {
		return delivery{}, nil, err
	}
	// 同一份资料的其他工作用途即使可用，也不能替代本次授权。
	q := SecretRead{Ref: reference(row), Book: j.OriginBookID, Scope: fmt.Sprintf("profile:%d:%s", j.ID, field)}
	use, err := r.Uses.current(ctx, tx, q)
	if err != nil || !viewID(use.EmploymentID, j.ID) || !viewID(use.ProfileID, v.ID) || use.CompanyKey == nil || *use.CompanyKey != j.EmployerKey {
		return delivery{}, nil, roles.ErrForbidden
	}
	return delivery{request: q, row: row}, use, nil
}

// dailySecret 恢复在职后仅已完整清除的证件、工资卡按待补处理，缺行、封存或载体异常仍拒绝读取。
func dailySecret(ctx context.Context, tx *ent.Tx, v *ent.HcmPerProfile) (*ent.HcmPerSecret, error) {
	active := s.And(s.EraseState("OPEN"), s.PurgedAtIsNil(), s.CipherNotNil())
	if v.FieldCode == "CARD" || v.FieldCode == "ID" {
		active = s.Or(active, s.And(s.EraseState("PURGED"), purgeCarrier()))
	}
	row, err := tx.HcmPerSecret.Query().Where(s.ID(*v.SecretID), s.TenantID(v.TenantID),
		s.PersonID(v.PersonID), s.Item(v.FieldCode), active).ForShare().Only(ctx)
	if err != nil {
		return nil, roles.ErrConflict
	}
	if row.EraseState == "PURGED" {
		return nil, nil
	}
	return row, nil
}

// DailyKind 启用录入可能没有单独标识行，只在该工作获准的原件上核实已登记的类型。
func (r SecretRepo) DailyKind(ctx context.Context, tx *ent.Tx, j *ent.HcmPerEmployment) (string, error) {
	d, _, err := r.dailyProfile(ctx, tx, j, "ID")
	if err != nil || d.row == nil || d.row.Marker == nil {
		return "", err
	}
	raw, err := r.Keys.verify(d.row)
	defer clear(raw)
	if err != nil {
		return "", err
	}
	// 与录入和正式入职两种登记口径逐项核对，只返回类型。
	for _, kind := range []string{"CN_ID", "ID", "PASSPORT", "OTHER"} {
		marker, e := r.Keys.DocumentMarker(kind, raw)
		if e != nil {
			return "", e
		}
		if marker == *d.row.Marker {
			return kind, nil
		}
	}
	return "", nil
}
