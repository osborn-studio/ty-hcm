// 按人员和企业业务日回查现行资料版本，只返回元数据和脱敏展示。
package data

import (
	"context"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperprofile"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ProfileCurrentQuery 业务日由调用方按账套时区换算成半开区间。
type ProfileCurrentQuery struct {
	Tenant int64     // 企业
	Person int64     // 人员根
	From   time.Time // 业务日起点
	To     time.Time // 业务日终点
}

// ProfileCurrentRow 只含版本定位和脱敏值，不携带密文。
type ProfileCurrentRow struct {
	Field       string     // 资料项
	Masked      string     // 脱敏展示
	ProfileID   int64      // 资料版本
	Edition     int64      // 版号
	RevisionID  *int64     // 来源修订
	CommandID   int64      // 来源命令
	ActiveFrom  time.Time  // 生效时刻
	ActiveUntil *time.Time // 失效时刻
}

// ReadProfileCurrent 取业务日内生效的最新版本，同日多个版本按版号取最新；工资卡另由 CurrentCard 查询。
func ReadProfileCurrent(ctx context.Context, tx *ent.Tx, q ProfileCurrentQuery) ([]ProfileCurrentRow, error) {
	if tx == nil || q.Tenant <= 0 || q.Person <= 0 || q.From.IsZero() || !q.To.After(q.From) {
		return nil, roles.ErrInvalid
	}
	// 工资卡由 CurrentCard 单独回查，本接口只取其余共用资料。
	rows, err := tx.HcmPerProfile.Query().Where(p.TenantID(q.Tenant), p.PersonID(q.Person), p.FieldCodeNEQ("CARD"),
		p.ActiveFromLT(q.To), p.Or(p.ActiveUntilIsNil(), p.ActiveUntilGT(q.From))).Order(ent.Asc(p.FieldFieldCode), ent.Desc(p.FieldEdition)).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]ProfileCurrentRow, 0, len(rows))
	// 同一字段同日多版按版号降序只保留最新一版。
	for _, row := range rows {
		if len(out) > 0 && out[len(out)-1].Field == row.FieldCode {
			continue
		}
		out = append(out, ProfileCurrentRow{Field: row.FieldCode, Masked: maskProfileValue(row.FieldCode), ProfileID: row.ID,
			Edition: row.Edition, RevisionID: row.RevisionID, CommandID: row.CommandID, ActiveFrom: row.ActiveFrom, ActiveUntil: row.ActiveUntil})
	}
	return out, nil
}

// maskProfileValue 查询接口不返回原文，所有资料项统一使用固定掩码。
func maskProfileValue(string) string {
	return "***"
}
