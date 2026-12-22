// 目录角色只更新非账套管理的部分，受管关系以真实分配为准。
package directory

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
)

// retainAssignments 保留已有的受管关系，不能根据历史分配重新添加已撤下的关系。
func retainAssignments(requested, current []uint32, managed []int64) []uint32 {
	owned := make(map[int64]bool, len(managed))
	for _, id := range managed {
		owned[id] = true
	}
	// 保留原始重复项供目录输入校验，避免写入请求底层数组。
	ids := append([]uint32(nil), requested...)
	for _, id := range requested {
		delete(owned, int64(id))
	}
	for _, id := range current {
		if owned[int64(id)] {
			ids = append(ids, id)
			delete(owned, int64(id))
		}
	}
	return ids
}

// preserveAssignments 在整单办理中只接收通用分工，将受控关系合回原有集合。
func (e *userEdit) preserveAssignments(ctx context.Context, tx *ent.Tx) error {
	if !e.KeepManaged || !e.Has("roleIds") || len(e.current.RoleIds) == 0 {
		return nil
	}
	var ids []int64
	err := tx.HcmAssignment.Query().Where(hcmassignment.TenantID(int64(e.TenantID)),
		hcmassignment.MembershipID(int64(e.member))).Select(hcmassignment.FieldRoleID).Scan(ctx, &ids)
	if err != nil {
		return err
	}
	e.Data.RoleIds = retainAssignments(e.Data.RoleIds, e.current.RoleIds, ids)
	return nil
}
