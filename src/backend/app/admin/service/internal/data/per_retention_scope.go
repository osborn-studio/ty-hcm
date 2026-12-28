// 读取时锁内按不可变资料身份核对内容归类，不持有删除或副本切换许可。
package data

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperasset"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/per"
)

// Uses 正常查阅和复制共用同一批量核验入口。
func (r RetentionRepo) Uses() UseGuard { return UseGuard{Clock: r, Scopes: r.Scopes} }

// Scopes 不接收客户端的内容分类和拆分结果，不查询密文列。
func (r RetentionRepo) Scopes(ctx context.Context, tx *ent.Tx, links []SecretLink) (map[SecretLink]per.PurgeScope, error) {
	if tx == nil || len(links) == 0 || links[0].Tenant <= 0 {
		return nil, errSecret
	}
	ids := make([]int64, len(links))
	for n, v := range links {
		if v.Tenant != links[0].Tenant || v.ID <= 0 || v.UID == "" {
			return nil, errSecret
		}
		ids[n] = v.ID
	}
	return verifyScopes(ctx, tx, links, ids)
}

// verifyScopes 已封底件不能重新获得原件读取许可。
func verifyScopes(ctx context.Context, tx *ent.Tx, links []SecretLink, ids []int64) (map[SecretLink]per.PurgeScope, error) {
	values, err := tx.HcmPerSecret.Query().Where(s.TenantID(links[0].Tenant), s.IDIn(ids...), s.EraseState("OPEN"), s.EraseEpoch(0), s.PurgedAtIsNil()).
		Select(s.FieldTenantID, s.FieldID, s.FieldUID, s.FieldItem).All(ctx)
	if err != nil || len(values) != len(links) {
		return nil, errSecret
	}
	index := retentionIndex(values, func(v *ent.HcmPerSecret) int64 { return v.ID })
	for _, v := range links {
		if index[v.ID] == nil || reference(index[v.ID]).Freeze() != v {
			return nil, errSecret
		}
	}
	return readScopes(ctx, tx, links, ids)
}

// readScopes 跨人原件和不同用途混合附件必须保全并切换到独立副本才能继续使用。
func readScopes(ctx context.Context, tx *ent.Tx, links []SecretLink, _ []int64) (map[SecretLink]per.PurgeScope, error) {
	return readScopesMode(ctx, tx, links, false)
}

// readPurgeScopes 清除守卫额外接受可由既有库内引用定位的说明和报告，未定位仍拒绝。
func readPurgeScopes(ctx context.Context, tx *ent.Tx, links []SecretLink) (map[SecretLink]per.PurgeScope, error) {
	return readScopesMode(ctx, tx, links, true)
}

// readScopesMode 共用用途和载体读取，是否接特殊类别由调用场景决定。
func readScopesMode(ctx context.Context, tx *ent.Tx, links []SecretLink, purge bool) (map[SecretLink]per.PurgeScope, error) {
	uses, files, err := scopeRows(ctx, tx, links)
	if err != nil {
		return nil, err
	}
	// 聚合读取与特殊类别定位分开，普通读取不进入后一步。
	out, err := groupScopesMode(links, uses, files, purge)
	if err != nil || !purge {
		return out, err
	}
	if err = classifySpecialScopes(ctx, tx, out, uses); err != nil {
		return nil, errSecret
	}
	return out, nil
}

// scopeRows 一次读取用途与载体元数据，不读取任何密文。
func scopeRows(ctx context.Context, tx *ent.Tx, links []SecretLink) ([]*ent.HcmPerRetention, map[int64]*ent.HcmPerAsset, error) {
	ids := make([]int64, len(links))
	for i, link := range links {
		ids[i] = link.ID
	}
	uses, err := tx.HcmPerRetention.Query().Where(u.TenantID(links[0].Tenant), u.SecretIDIn(ids...)).
		Select(u.FieldID, u.FieldTenantID, u.FieldCompanyKey, u.FieldSecretID, u.FieldSubjectKey, u.FieldScopeKey, u.FieldBookID, u.FieldCaseID, u.FieldEmploymentID, u.FieldProfileID, u.FieldDueAt).All(ctx)
	if err != nil {
		return nil, nil, errSecretFault
	}
	// 载体只需分类和长度，不加载正文。
	assets, err := tx.HcmPerAsset.Query().Where(a.TenantID(links[0].Tenant), a.SecretIDIn(ids...)).
		Select(a.FieldSecretID, a.FieldCategory, a.FieldSizeBytes).All(ctx)
	if err != nil {
		return nil, nil, errSecretFault
	}
	return uses, retentionIndex(assets, func(v *ent.HcmPerAsset) int64 { return v.SecretID }), nil
}

// groupScopes 按原件聚合，不把同批的其他人当成本件用途。
func groupScopesMode(links []SecretLink, uses []*ent.HcmPerRetention, files map[int64]*ent.HcmPerAsset, purge bool) (map[SecretLink]per.PurgeScope, error) {
	group := make(map[int64][]*ent.HcmPerRetention)
	for _, v := range uses {
		group[v.SecretID] = append(group[v.SecretID], v)
	}
	out := make(map[SecretLink]per.PurgeScope, len(links))
	for _, v := range links {
		// 普通资料走既有分类，特殊类别清除时才允许先保留未定位形态。
		scope, ok := readScope(v, group[v.ID], files[v.ID])
		if !ok && purge && specialItem(v.Item) {
			scope, ok = scopeSubjects(group[v.ID])
		}
		if !ok {
			return nil, errSecret
		}
		out[v] = scope
	}
	return out, nil
}

// readScope 未明确归类的说明、报告和普通附件不能猜测内容。
func readScope(link SecretLink, uses []*ent.HcmPerRetention, file *ent.HcmPerAsset) (per.PurgeScope, bool) {
	scope, ok := scopeSubjects(uses)
	if !ok || len(uses) == 0 {
		return scope, false
	}
	// 结构化字段仍逐份核期，不能把它们归为证卡、跨人混件或附件。
	if structuredItem(link.Item) {
		return scope, file == nil && !scope.Mixed
	}
	// 证卡槽位须有归档材料证明，混件标记沿用同一原件多份用途。
	if link.Item == "ASSET" {
		scope.Mixed = scope.Mixed || len(uses) > 1
	}
	scopeItem(link.Item, file, &scope)
	return scope, scope.Certificate
}

// scopeSubjects 核每份用途都有主体，并标记跨人混件。
func scopeSubjects(uses []*ent.HcmPerRetention) (per.PurgeScope, bool) {
	scope := per.PurgeScope{}
	for _, v := range uses {
		if v.SubjectKey == nil || *v.SubjectKey == "" {
			return scope, false
		}
		if *v.SubjectKey != *uses[0].SubjectKey {
			scope.Mixed = true
		}
	}
	return scope, true
}

// structuredItem 列出不按证卡期限清除的结构化资料类别。
func structuredItem(item string) bool {
	switch item {
	case "OFFER", "NAME", "PHONE", "PROFILE", "NOTE":
		return true
	}
	return false
}

// scopeItem 只补充证卡、资产类别和文件体积，未知类别不取得证卡资格。
func scopeItem(item string, file *ent.HcmPerAsset, scope *per.PurgeScope) {
	switch item {
	case "ID", "CARD", "READING":
		scope.Certificate = true
	case "ASSET":
		scope.Certificate = certificateAsset(file)
		if file != nil && file.SizeBytes > 0 {
			scope.Size = uint64(file.SizeBytes)
		}
	}
}

// readDecisions 直接在本次已锁的用途上附加实时截止，供提交与分段交付复验。
func (g UseGuard) readDecisions(ctx context.Context, tx *ent.Tx, rows []*ent.HcmPerRetention) (map[PurgeUse]PurgeDecision, error) {
	keys, _ := purgeUses(rows)
	if clock, ok := g.Clock.(interface {
		classify(context.Context, *ent.Tx, []*ent.HcmPerRetention, []PurgeUse) (map[PurgeUse]PurgeDecision, error)
	}); ok {
		return clock.classify(ctx, tx, rows, keys)
	}
	return g.Clock.Classify(ctx, tx, keys)
}

// certificateAsset 仅识别已核准的证卡照片类别。
func certificateAsset(file *ent.HcmPerAsset) bool {
	if file == nil {
		return false
	}
	switch file.Category {
	case "ID_FRONT", "ID_BACK", "ID_BOTH", "ID_INFO", "BANK_CARD":
		return true
	}
	return false
}
