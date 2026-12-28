// 刷新多张入职单时按根单批量装载经办链，历史角色分类与 LoadParties 共用。
package perstore

import (
	"context"
	"maps"
	"slices"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	i "go-wind-admin/app/admin/service/internal/data/ent/hcmperinvolvement"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/flow"
)

// rootHandlers 同企业内的业务根按账套隔离，只有经办和提交身份参与摘要。
type rootHandlers struct {
	book     int64   // 原单账套
	bindings []int64 // 历任经办和提交人的绑定
	parties  Parties // 历次办理角色
}

// NameHandlers 按根单返回全部原经办及委托人，不读取与本次回避无关的审批任务。
func NameHandlers(ctx context.Context, tx *ent.Tx, docs []*ent.HcmPerDocket) (map[int64][]string, error) {
	roots := map[int64]*rootHandlers{}
	for _, doc := range docs {
		if roots[doc.RootCaseID] == nil {
			roots[doc.RootCaseID] = &rootHandlers{book: doc.BookID}
		}
		root := roots[doc.RootCaseID]
		if root.book != doc.BookID {
			return nil, flow.ErrConflict
		}
		root.bindings = append(root.bindings, doc.OwnerBindingID)
	}
	tenant := docs[0].TenantID
	if err := loadNameRevisions(ctx, tx, tenant, roots); err != nil {
		return nil, err
	}
	roles, err := tx.HcmPerInvolvement.Query().Where(i.TenantID(tenant), i.RootCaseIDIn(slices.Sorted(maps.Keys(roots))...)).All(ctx)
	if err != nil {
		return nil, err
	}
	for _, v := range roles {
		if root := roots[v.RootCaseID]; root.book == v.BookID {
			root.parties.addRole(v)
		}
	}
	return resolveNameHandlers(ctx, tx, roots)
}

// loadNameRevisions 一次装入关联改期原单和全部修订，旧经办也要回避。
func loadNameRevisions(ctx context.Context, tx *ent.Tx, tenant int64, roots map[int64]*rootHandlers) error {
	docs, err := tx.HcmPerDocket.Query().Where(d.TenantID(tenant), d.RootCaseIDIn(slices.Sorted(maps.Keys(roots))...)).Select(d.FieldCaseID, d.FieldRootCaseID, d.FieldBookID).All(ctx)
	if err != nil {
		return err
	}
	cases := map[int64]*rootHandlers{}
	for _, doc := range docs {
		if root := roots[doc.RootCaseID]; root.book == doc.BookID {
			cases[doc.CaseID] = root
		}
	}
	rows, err := tx.HcmRevision.Query().Where(r.TenantID(tenant), r.CaseIDIn(slices.Sorted(maps.Keys(cases))...)).Select(r.FieldCaseID, r.FieldBookID, r.FieldOwnerBindingID, r.FieldSubmitterBindingID).All(ctx)
	if err != nil {
		return err
	}
	for _, v := range rows {
		root := cases[v.CaseID]
		if root.book != v.BookID {
			return flow.ErrConflict
		}
		root.bindings = append(root.bindings, v.OwnerBindingID)
		if v.SubmitterBindingID != nil {
			root.bindings = append(root.bindings, *v.SubmitterBindingID)
		}
	}
	return nil
}

// resolveNameHandlers 批量还原历史绑定，缺任一自然人即拒绝冻结。
func resolveNameHandlers(ctx context.Context, tx *ent.Tx, roots map[int64]*rootHandlers) (map[int64][]string, error) {
	var ids []int64
	for _, v := range roots {
		ids = append(ids, v.bindings...)
	}
	rows, err := tx.HcmPersonBinding.Query().Where(b.IDIn(ids...)).Select(b.FieldID, b.FieldPersonKey).All(ctx)
	if err != nil {
		return nil, err
	}
	people := map[int64]string{}
	for _, v := range rows {
		people[v.ID] = v.PersonKey
	}
	// 最终的排序和去重统一由 FreezeNameGroup 处理。
	out := map[int64][]string{}
	for id, v := range roots {
		chain := v.parties.Handlers
		for _, key := range v.bindings {
			chain = append(chain, people[key])
		}
		if !keys(chain...) {
			return nil, flow.ErrConflict
		}
		out[id] = chain
	}
	return out, nil
}
