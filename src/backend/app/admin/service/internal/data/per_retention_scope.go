// 读取时锁内按不可变资料身份核对内容归类，不持有删除或副本切换许可。
package data

import (
	"context"
	"strings"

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
func readScopes(ctx context.Context, tx *ent.Tx, links []SecretLink, ids []int64) (map[SecretLink]per.PurgeScope, error) {
	uses, err := tx.HcmPerRetention.Query().Where(u.TenantID(links[0].Tenant), u.SecretIDIn(ids...)).
		Select(u.FieldSecretID, u.FieldSubjectKey, u.FieldScopeKey).All(ctx)
	if err != nil {
		return nil, errSecretFault
	}
	assets, err := tx.HcmPerAsset.Query().Where(a.TenantID(links[0].Tenant), a.SecretIDIn(ids...)).Select(a.FieldSecretID, a.FieldCategory).All(ctx)
	if err != nil {
		return nil, errSecretFault
	}
	files := retentionIndex(assets, func(v *ent.HcmPerAsset) int64 { return v.SecretID })
	return groupScopes(links, uses, files)
}

// groupScopes 按原件聚合，不把同批的其他人当成本件用途。
func groupScopes(links []SecretLink, uses []*ent.HcmPerRetention, files map[int64]*ent.HcmPerAsset) (map[SecretLink]per.PurgeScope, error) {
	group := make(map[int64][]*ent.HcmPerRetention)
	for _, v := range uses {
		group[v.SecretID] = append(group[v.SecretID], v)
	}
	out := make(map[SecretLink]per.PurgeScope, len(links))
	for _, v := range links {
		scope, ok := readScope(v, group[v.ID], files[v.ID])
		if !ok {
			return nil, errSecret
		}
		out[v] = scope
	}
	return out, nil
}

// readScope 未明确归类的说明、报告和普通附件不能猜测内容。
func readScope(link SecretLink, uses []*ent.HcmPerRetention, file *ent.HcmPerAsset) (per.PurgeScope, bool) {
	scope := per.PurgeScope{}
	for _, v := range uses {
		if v.SubjectKey == nil || *v.SubjectKey == "" {
			return scope, false
		}
		if *v.SubjectKey != *uses[0].SubjectKey {
			scope.Mixed = true
		}
	}
	return classifyReadScope(link, uses, file, scope)
}

// classifyReadScope 识别已批准内容类别，未知用途保持拒绝。
func classifyReadScope(link SecretLink, uses []*ent.HcmPerRetention, file *ent.HcmPerAsset, scope per.PurgeScope) (per.PurgeScope, bool) {
	// 证件槽位须有归档材料证明。
	switch link.Item {
	case "TEMP":
		// 仅独立的启用名单原批可核期，其他临时件保持关闭。
		return scope, len(uses) == 1 && file == nil && strings.HasPrefix(uses[0].ScopeKey, "opening:")
	case "REASON":
		// 代录说明及核卡意见只允许单一已核用途，不通用放行附件。
		return scope, len(uses) == 1 && file == nil && (uses[0].ScopeKey == "entry/proxy" || uses[0].ScopeKey == CardOpinionScope || uses[0].ScopeKey == OldStaffNote)
	case "OFFER", "NAME", "PHONE", "PROFILE", "NOTE":
		// 结构化字段仍逐份核期。不能把它们归为证卡、跨人混件或附件。
		return scope, len(uses) > 0 && file == nil && !scope.Mixed
	case "ID", "CARD", "READING":
		scope.Certificate = true
	case "ASSET":
		return classifyAssetScope(uses, file, scope)
	}
	return scope, len(uses) > 0 && scope.Certificate
}

// classifyAssetScope 更正证明只允许独立工作用途，证卡仍按原有混件规则核期。
func classifyAssetScope(uses []*ent.HcmPerRetention, file *ent.HcmPerAsset, scope per.PurgeScope) (per.PurgeScope, bool) {
	if file != nil && file.Category == "PROOF" {
		return scope, len(uses) == 1 && (profileProofScope(uses[0].ScopeKey) || uses[0].ScopeKey == OldStaffProof)
	}
	scope.Certificate = certificateAsset(file)
	scope.Mixed = scope.Mixed || len(uses) > 1
	return scope, len(uses) > 0 && scope.Certificate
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

// certificateAsset 登记表和其他材料可能夹带证卡原文，沿用证卡清除范围。
func certificateAsset(file *ent.HcmPerAsset) bool {
	if file == nil {
		return false
	}
	switch file.Category {
	case "ID_FRONT", "ID_BACK", "ID_BOTH", "ID_INFO", "BANK_CARD", per.CategoryEntryForm, per.CategoryOther:
		return true
	}
	return false
}

// profileProofScope 限定正式资料上传登记的证明槽位。
func profileProofScope(scope string) bool {
	return strings.HasPrefix(scope, "profile/NAME/PROOF/") || strings.HasPrefix(scope, "profile/ID/PROOF/")
}
