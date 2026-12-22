// 选择引用绑定原批次的完整组序，允许受控追加。
package directory

import (
	"context"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perselect"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// scope 冻结经办人、批次及不可变组序。
func (gs groupList) scope(b *ent.HcmPerBatch) string {
	keys := make([]string, len(gs))
	for i, g := range gs {
		keys[i] = g.GroupKey
	}
	return orgDigest(b.TenantID, b.BookID, b.OwnerID, b.BindingID, b.ID, b.Digest, keys)
}

// selected 引用失效或空引用文件不得降级成默认整批。
func (gs groupList) selected(b *ent.HcmPerBatch, ref string) ([]string, error) {
	if ref == "" {
		return nil, nil
	}
	bits, err := perstore.LoadSelection(gs.scope(b), ref)
	if err != nil || len(bits) != (len(gs)+7)/8 {
		return nil, roles.ErrConflict
	}
	// 还原选择时拒绝空结果。
	var keys []string
	for i, g := range gs {
		if bits[i/8]&(1<<(i%8)) != 0 {
			keys = append(keys, g.GroupKey)
		}
	}
	if len(keys) == 0 {
		return nil, roles.ErrConflict
	}
	return keys, nil
}

// ImportSelect 仅接受非空的有界小块，重复和跨批次键均拒绝。
func (s SelfAccess) ImportSelect(ctx context.Context, q *api.PersonnelImportSelectRequest) (*api.PersonnelImportSelectionReply, error) {
	if q.Batch == nil || len(q.Keys) < 1 || len(q.Keys) > 256 {
		return nil, roles.ErrInvalid
	}
	var b *ent.HcmPerBatch
	var gs groupList
	err := s.fileWork(ctx, q.Batch.ObjectId, false, func(x *importSession) error {
		var err error
		// 先确认原批次可办理再暂存选组。
		b, err = x.ready(q.Batch)
		if err != nil {
			return err
		}
		gs, err = x.groups(b)
		return err
	})
	if err != nil {
		return nil, err
	}
	return gs.appendKeys(b, q)
}

// ready 预检后权限、配置或模板变更须重新上传。
func (x *importSession) ready(q *api.PersonnelImportBatchRequest) (*ent.HcmPerBatch, error) {
	b, err := x.applyBatch(q)
	if err != nil {
		return nil, err
	}
	ok, err := x.eligible(b)
	if err != nil {
		return nil, err
	}
	// 旧规则失效后不能继续追加。
	if !ok {
		return nil, roles.ErrConflict
	}
	return b, nil
}

// appendKeys 原选择保持不可变，追加后返回新的引用。
func (gs groupList) appendKeys(b *ent.HcmPerBatch, q *api.PersonnelImportSelectRequest) (*api.PersonnelImportSelectionReply, error) {
	old, err := gs.selected(b, q.Previous)
	if err != nil {
		return nil, err
	}
	keys, err := perselect.Choose(gs.choices(), append(old, q.Keys...))
	if err != nil {
		return nil, roles.ErrConflict
	}
	return gs.storeKeys(b, keys)
}

// storeKeys 以固定组序压缩大批量选择。
func (gs groupList) storeKeys(b *ent.HcmPerBatch, keys []string) (*api.PersonnelImportSelectionReply, error) {
	bits := make([]byte, (len(gs)+7)/8)
	n := 0
	// 两者均按组键有序，单次扫描生成位图。
	for i, g := range gs {
		if n < len(keys) && g.GroupKey == keys[n] {
			bits[i/8] |= 1 << (i % 8)
			n++
		}
	}
	ref, err := perstore.StoreSelection(gs.scope(b), bits)
	if err != nil {
		return nil, err
	}
	return &api.PersonnelImportSelectionReply{Selection: ref, Count: uint32(n)}, nil
}
