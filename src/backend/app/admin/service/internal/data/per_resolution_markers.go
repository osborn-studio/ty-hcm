// 两方核实只读取被核档案在用的独立标记，不打开旧号码或重新密封临时输入。
package data

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperprofile"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ResolutionMarkers 已由原单服务核准的证件种类和资料库，不保存当面号码。
type ResolutionMarkers struct {
	Store SecretRepo // 0019 密钥与资料范围
	Kind  string     // 已核的证件类型
}

// Compare 在双根及在办核实后调用，先锁定各自的正式证件版本再按标记比对。
func (m ResolutionMarkers) Compare(ctx context.Context, tx *ent.Tx, pair ResolutionPair) (func(int64, []byte) string, error) {
	if tx == nil || m.Store.Keys == nil || m.Store.Keys.tenant != pair.Tenant || !itemCode.MatchString(m.Kind) {
		return nil, ErrPERDependency
	}
	held, err := m.load(ctx, tx, pair)
	if err != nil {
		return nil, err
	}
	// 不把证件号码捕获到闭包里。调用方核对后立即清除输入。
	return func(id int64, raw []byte) string {
		if id != pair.From && id != pair.To {
			return ""
		}
		value, err := m.Store.Keys.documentTags(m.Kind, raw)
		if err != nil {
			return ""
		}
		if value.previous != "" && held[id] == value.previous {
			return "MATCH"
		}
		return markerResult(held[id], value.current)
	}, nil
}

// markerResult 未登记标记和确有差异须分别核实，不能视为命中。
func markerResult(held, value string) string {
	if held == "" {
		return "MISSING"
	}
	if held != value {
		return "MISMATCH"
	}
	return "MATCH"
}

// load 按主键批量锁定当前版，已清除的旧档仍可使用原登记标记。
func (m ResolutionMarkers) load(ctx context.Context, tx *ent.Tx, k ResolutionPair) (map[int64]string, error) {
	profiles, err := tx.HcmPerProfile.Query().Where(p.TenantID(k.Tenant), p.PersonIDIn(k.From, k.To), p.FieldCode("ID"), p.ActiveUntilIsNil()).
		Order(p.ByID()).ForUpdate().All(ctx)
	if err != nil {
		return nil, err
	}
	refs := map[int64]int64{}
	var ids []int64
	for _, row := range profiles {
		if row.SecretID == nil || refs[row.PersonID] != 0 {
			return nil, roles.ErrConflict
		}
		refs[row.PersonID] = *row.SecretID
		ids = append(ids, *row.SecretID)
	}
	// 只取必要的人员键和标记，无须读取密文正文。
	rows, err := tx.HcmPerSecret.Query().Where(s.TenantID(k.Tenant), s.Item("ID"), s.IDIn(ids...)).Order(s.ByID()).ForUpdate().
		Select(s.FieldID, s.FieldPersonID, s.FieldMarker).All(ctx)
	if err != nil || len(rows) != len(ids) {
		return nil, roles.ErrConflict
	}
	return markerOwners(refs, rows)
}

// markerOwners 逐行核对真实根，不允许错归属、缺载体或损坏的标记冒充一方已命中。
func markerOwners(ids map[int64]int64, rows []*ent.HcmPerSecret) (map[int64]string, error) {
	out := make(map[int64]string)
	for _, row := range rows {
		if row.PersonID == nil || ids[*row.PersonID] != row.ID {
			return nil, roles.ErrConflict
		}
		if row.Marker != nil {
			if !digestOK(*row.Marker) {
				return nil, roles.ErrConflict
			}
			out[*row.PersonID] = *row.Marker
		}
	}
	return out, nil
}
