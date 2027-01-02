// 现行工资卡按业务日取唯一在用版本，卡号正文仍须走受控查看。
package data

import (
	"cmp"
	"context"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperprofile"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/roles"
)

// CardQuery 指定企业与人员，业务日由调用方按账套时区换算为零时。
type CardQuery struct {
	Tenant int64     // 企业
	Person int64     // 永久档案
	At     time.Time // 业务日零时
}

// CardCurrent 只给定位、版本和有效期，开户行与卡号正文另行授准读取。
type CardCurrent struct {
	ProfileID int64      // 现行资料版
	Edition   int64      // 资料版号
	Secret    int64      // 密文引用
	UID       string     // 受控查看使用的不可变编号
	Revision  *int64     // 来源修订
	From      time.Time  // 生效时刻
	Until     *time.Time // 失效时刻
}

// CurrentCard 供详情和离职恢复复用，重复在用或密文不可用时都失败。
func CurrentCard(ctx context.Context, db *ent.Client, q CardQuery) (CardCurrent, error) {
	if db == nil || q.Tenant <= 0 || q.Person <= 0 || q.At.IsZero() {
		return CardCurrent{}, roles.ErrInvalid
	}
	rows, err := db.HcmPerProfile.Query().Where(p.TenantID(q.Tenant), p.PersonID(q.Person), p.FieldCode("CARD"),
		p.ActiveFromLTE(q.At), p.Or(p.ActiveUntilIsNil(), p.ActiveUntilGT(q.At))).Order(ent.Desc(p.FieldID)).All(ctx)
	if err != nil {
		return CardCurrent{}, err
	}
	// 同日多个在用版本不能任选，交付前必须先核对资料。
	if len(rows) == 0 {
		return CardCurrent{}, roles.ErrNotFound
	}
	if len(rows) > 1 {
		return CardCurrent{}, roles.ErrConflict
	}
	return currentCardRow(ctx, db, q, rows[0])
}

// currentCardRow 核对该版密文仍在用，不在此处解密或回传正文。
func currentCardRow(ctx context.Context, db *ent.Client, q CardQuery, row *ent.HcmPerProfile) (CardCurrent, error) {
	if row.SecretID == nil {
		return CardCurrent{}, roles.ErrConflict
	}
	value, err := db.HcmPerSecret.Query().Where(s.ID(*row.SecretID), s.TenantID(q.Tenant),
		s.Item("CARD"), s.CipherNotNil(), s.PurgedAtIsNil(), s.EraseState("OPEN")).Only(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return CardCurrent{}, err
	}
	if err != nil {
		return CardCurrent{}, roles.ErrNotFound
	}
	// 合并转入的卡仍记原主，同样是本人的在用卡。
	if ok, err := (profileOwner{tenant: q.Tenant, person: q.Person}).holdsCard(ctx, db, value.PersonID); err != nil || !ok {
		return CardCurrent{}, cmp.Or(err, roles.ErrNotFound)
	}
	return CardCurrent{ProfileID: row.ID, Edition: row.Edition, Secret: value.ID, UID: value.UID,
		Revision: row.RevisionID, From: row.ActiveFrom, Until: row.ActiveUntil}, nil
}
