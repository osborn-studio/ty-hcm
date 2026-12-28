// 同名证明按整套授权批量取证，每件仍有单独的展示摘要。
package data

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	v "go-wind-admin/app/admin/service/internal/data/ent/hcmperviewlog"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"slices"
)

// nameBatch 在当前核查的真实来源内比对整套资料，候选、代次或版本不符均拒绝。
func (p NamePacket) nameBatch(ctx context.Context, tx *ent.Tx) (*viewFrame, error) {
	r, v := p.Repo, p.Route
	if tx == nil || r.Store.Keys == nil || r.Store.Keys.tenant != v.Tenant || r.Revision == nil || r.Authorize == nil || v.Purpose != "NAME" || !v.Valid() {
		return nil, roles.ErrConflict
	}
	set, err := r.Revision(ctx, tx, per.ViewRequest{Route: v})
	if err == errNameDocumentMissing {
		return nil, err
	}
	if err != nil || p.Command.CanViewName() != nil {
		return nil, roles.ErrConflict
	}
	// 复核本次意见所指候选，禁止替换同组另一人的展示依据。
	files, err := p.Command.NameOriginalSet(ctx, tx, v, p.Repo.Store)
	if err != nil || !slices.Equal(files, set.Files) {
		return nil, roles.ErrConflict
	}
	if len(files) == 0 {
		return p.rosterFrame(ctx, tx)
	}
	return p.withNewID(ctx, tx, set)
}

// nameScopes 在内存中重算单件展示时的授权、文件版次及用途摘要。
func (f *viewFrame) nameScopes() ([]string, map[int64]string, error) {
	scopes := make([]string, 0, len(f.pieces))
	items := make(map[int64]string, len(f.pieces))
	for _, p := range f.pieces {
		single := viewFrame{grant: f.grant, set: per.OriginalSet{Files: []per.Original{p.file}}}
		if !single.set.Valid("NAME") || single.fingerprint([]viewVersion{p.version}) != nil || items[p.file.ID] != "" {
			return nil, nil, roles.ErrConflict
		}
		scopes = append(scopes, single.scope)
		items[p.file.ID] = single.scope
	}
	return scopes, items, nil
}

// nameHistory 一次取回本组所有逐件日志，逐行核对所属原件后按返回顺序重放展示阶段。
func (f *viewFrame) nameHistory(ctx context.Context) ([]string, error) {
	scopes, items, err := f.nameScopes()
	if err != nil {
		return nil, err
	}
	rows, err := baseViews(f.Tx, f.grant.Route).Where(v.ScopeDigestIn(scopes...), v.SetDigest(f.digest)).Order(v.ByID()).All(ctx)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		if row.AssetID == nil || items[*row.AssetID] != row.ScopeDigest {
			return nil, roles.ErrConflict
		}
	}
	// 与 0021 共用阶段机、完整性检查和最早截止条件。
	seen, err := f.stages(rows)
	if err != nil || !f.live(ctx) || f.complete(seen) != nil {
		return nil, roles.ErrConflict
	}
	return scopes, nil
}
