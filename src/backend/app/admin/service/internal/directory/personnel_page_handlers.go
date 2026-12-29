// 依原办理绑定批量核对本企业账号姓名，不回传人员键和账号名。
package directory

import (
	"context"
	"encoding/json"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	rev "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	u "go-wind-admin/app/admin/service/internal/data/ent/user"
	"math"
)

// pageHandlers 以原绑定定位原经办人，始终限制企业。
func pageHandlers(ctx context.Context, tx *ent.Tx, tenant uint32, ids []int64) (map[int64]string, error) {
	bindings, err := tx.HcmPersonBinding.Query().Where(b.IDIn(ids...)).All(ctx)
	if err != nil {
		return nil, err
	}
	byID, err := handlerUsers(ctx, tx, tenant, bindings)
	if err != nil {
		return nil, err
	}
	out := map[int64]string{}
	for _, v := range bindings {
		out[v.ID] = byID[v.UserID]
	}
	return out, nil
}

// handlerUsers 批量查本企业实名，不回退到登录名。
func handlerUsers(ctx context.Context, tx *ent.Tx, tenant uint32, bindings []*ent.HcmPersonBinding) (map[int64]string, error) {
	var users []uint32
	for _, row := range bindings {
		if row.UserID > 0 && row.UserID <= math.MaxUint32 {
			users = append(users, uint32(row.UserID))
		}
	}
	rows, err := tx.User.Query().Where(u.TenantID(tenant), u.IDIn(users...)).Select(u.FieldRealname, u.FieldID).All(ctx)
	if err != nil {
		return nil, err
	}
	// 只投影实名。
	byID := map[int64]string{}
	for _, v := range rows {
		if v.Realname != nil {
			byID[int64(v.ID)] = *v.Realname
		}
	}
	return byID, nil
}

// handlerLabel 无正式姓名时不泄露办理人标识。
func handlerLabel(names map[int64]string, id int64) string {
	if names[id] == "" {
		return data.MissingName
	}
	return names[id]
}

// historyNames 以原修订的提交人作经办人，不借用现任人员。
func (d pageDetail) historyNames(ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	rows, err := d.Tx.HcmRevision.Query().Where(rev.TenantID(d.job.TenantID), rev.IDIn(ids...)).Select(rev.FieldID, rev.FieldSubmitterBindingID, rev.FieldPayload).All(d.ctx)
	if err != nil {
		return err
	}
	owner, bindings := historyOwners(rows)
	labels := historyMoves(rows)
	names, err := pageHandlers(d.ctx, d.Tx, d.Actor.TenantID, bindings)
	if err != nil {
		return err
	}
	// 用原段序列回填，不按提交人重新排序。
	for i, id := range ids {
		d.item.Events[i].Handler = handlerLabel(names, owner[id])
		d.item.Events[i].MoveType = compareText(labels[id])
	}
	return nil
}

// historyOwners 从各修订提取实际存在的提交人绑定。
func historyOwners(rows []*ent.HcmRevision) (map[int64]int64, []int64) {
	var bindings []int64
	owner := map[int64]int64{}
	for _, v := range rows {
		if v.SubmitterBindingID != nil {
			owner[v.ID] = *v.SubmitterBindingID
			bindings = append(bindings, *v.SubmitterBindingID)
		}
	}
	return owner, bindings
}

// historyMoves 只用原任职已获权的修订，还原晋升等本次变动名称。
func historyMoves(rows []*ent.HcmRevision) map[int64]string {
	out := map[int64]string{}
	for _, r := range rows {
		var p entryPayload
		if json.Unmarshal(r.Payload, &p) == nil {
			out[r.ID] = p.moveLabel()
		}
	}
	return out
}
