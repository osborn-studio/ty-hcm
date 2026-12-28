// 入职送审与批准在组池查本单原件时才要求材料依赖，不阻断其他业务和独立退回。
package service

import (
	"context"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
)

// checkedOriginals 沿用原件服务的整批核实和实际审批人核看，仅区分依赖缺失。
type checkedOriginals struct {
	directory.OriginalAccess // 0021 的真实核看服务
}

// checkEntryMaterials 只约束需要按原件决定能否继续的动作。
func checkEntryMaterials(w *directory.Workflow, in *api.PersonnelApprovalAction) {
	if in.GetAction() != "SUBMIT" && in.GetAction() != "APPROVE" {
		return
	}
	access, ok := w.ApprovalViews.(directory.OriginalAccess)
	if w.ApprovalViews == nil {
		access.Workflow = *w
	} else if !ok {
		return
	}
	w.ApprovalViews = checkedOriginals{access}
}

// NameSourceStore 同名核对从包装器取回同一资料仓储。
func (v checkedOriginals) NameSourceStore() data.SecretRepo {
	return v.Store
}

// CompleteOriginals 仅当出现已登记的入职修订时才判定本企业的依赖。
func (v checkedOriginals) CompleteOriginals(ctx context.Context, tx *ent.Tx, q directory.ApprovalRevisions) (map[int64]bool, error) {
	if len(q.IDs) > 0 {
		if err := v.Store.EntryMaterials(q.Tenant, "ASSET"); err != nil {
			return nil, err
		}
	}
	rows, err := v.OriginalAccess.CompleteOriginals(ctx, tx, q)
	if err != nil {
		return nil, err
	}
	checks := data.EntryReviews{Store: v.Store, Tenant: q.Tenant, Book: q.Book, Complete: rows}
	if err = checks.Require(ctx, tx); err != nil {
		return nil, err
	}
	return rows, nil
}
