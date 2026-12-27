// 办理服务仅将核准后的资料和原因密封，其他版本、现值采用和审批继续由原命令负责。
package service

import (
	"context"
	"encoding/json"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ProfileMaterials 仅由已核定命令和资料范围的服务构造，办理事务内使用。
type ProfileMaterials struct {
	Store data.SecretRepo // 资料仓储
	Use   data.SecretUse  // 本次变更的单独用途
}

// ProfileRefs 分离新值和操作原因，查看新值不自动获得原因。
type ProfileRefs struct {
	Value  data.SecretRef // 新值版本
	Reason data.SecretRef // 操作原因
}

// SealChange 复用 0019 身份证号码及标记的单值写入，未获权的提交须由原命令拒绝。
func (m ProfileMaterials) SealChange(ctx context.Context, tx *ent.Tx, c Correction) (ProfileRefs, error) {
	if err := m.currentOwner(ctx, tx, c); err != nil {
		return ProfileRefs{}, err
	}
	reason, ok := per.ProfileText(c.Reason, 500)
	if !ok {
		return ProfileRefs{}, roles.ErrInvalid
	}
	// 校验和密封共用相同的居民身份证尾位。
	w := c.secretWrite(m.Use)
	ref, err := m.changeValue(ctx, tx, w)
	if err != nil {
		return ProfileRefs{}, err
	}
	// 原因只经单独授权用途读取。
	m.Use.Scope += "/reason"
	w = data.SecretWrite{Use: m.Use, Item: "REASON", Plain: []byte(reason)}
	own, err := m.writeValue(ctx, tx, w)
	if err != nil {
		return ProfileRefs{}, err
	}
	return ProfileRefs{Value: ref, Reason: own}, nil
}

// secretWrite 直接调用密封入口时也按证件种类规范化，保留原始号码的前导零。
func (c Correction) secretWrite(use data.SecretUse) data.SecretWrite {
	if c.Field == "ID" {
		c.Value = per.DocumentNumber(c.Kind, c.Value)
	}
	return data.SecretWrite{Use: use, Item: c.Field, Kind: c.Kind, Plain: []byte(c.Value)}
}

// writeValue 每份原文在密封后立即清空，失败也不保留在临时缓冲区。
func (m ProfileMaterials) writeValue(ctx context.Context, tx *ent.Tx, w data.SecretWrite) (data.SecretRef, error) {
	defer clear(w.Plain)
	return m.Store.Write(ctx, tx, w)
}

// currentOwner 锁内重验本次密封资料的登记人，禁止用历史别名覆盖现值。
func (m ProfileMaterials) currentOwner(ctx context.Context, tx *ent.Tx, c Correction) error {
	if tx == nil || m.Store.Keys == nil || m.Use.Person <= 0 || profileAction(c.Field) == "" || c.Value == "" {
		return roles.ErrInvalid
	}
	owner, err := tx.HcmPerPerson.Get(ctx, m.Use.Person)
	if err != nil || owner.TenantID != m.Use.Tenant || owner.PersonKey != m.Use.Subject || owner.State != "ACTIVE" {
		return roles.ErrConflict
	}
	return nil
}

// Seal 接原发单事务。创建新原单后才取得实际单号，不允许使用另一原单资料。
func (v IssuedTerms) Seal(store data.SecretRepo, issue data.EntryIssue) data.SealEntry {
	return func(ctx context.Context, tx *ent.Tx, id int64) (data.EntryRefs, error) {
		a := issue.Registration
		if tx == nil || store.Keys == nil || id <= 0 || a.Case != 0 && a.Case != id || issue.Store != v.Offer.Store || a.Company != v.Offer.Company || issue.Start != v.Offer.Start {
			return data.EntryRefs{}, roles.ErrConflict
		}
		use, err := a.IssueUse(ctx, tx, id)
		if err != nil {
			return data.EntryRefs{}, roles.ErrConflict
		}
		reason, ok := v.Proxy.normal(issue.Mode)
		if !ok {
			return data.EntryRefs{}, roles.ErrInvalid
		}
		// 原单用途由实际登记和命令产生，不能从上传票据继承。
		m := ProfileMaterials{Store: store, Use: use}
		return m.issueRefs(ctx, tx, IssuedTerms{Offer: v.Offer, Proxy: reason})
	}
}

// issueRefs 工资金额随核准安排保存，代录原因单独授权。
func (m ProfileMaterials) issueRefs(ctx context.Context, tx *ent.Tx, v IssuedTerms) (data.EntryRefs, error) {
	ref, err := m.record(ctx, tx, "OFFER", v.Offer)
	if err != nil {
		return data.EntryRefs{}, err
	}
	out := data.EntryRefs{Offer: ref.ID}
	if v.Proxy.Kind == "" {
		return out, nil
	}
	// 代录说明独立于用工安排，不能借查看安排权限读取。
	m.Use.Scope = "entry/proxy"
	ref, err = m.record(ctx, tx, "REASON", map[string]string{"kind": v.Proxy.Kind, "detail": v.Proxy.Detail})
	if err != nil {
		return data.EntryRefs{}, err
	}
	out.Reason = ref.ID
	return out, nil
}

// record 结构化原文只在本次密封期间存在，禁止将密文版本当作原件版本。
func (m ProfileMaterials) record(ctx context.Context, tx *ent.Tx, item string, v any) (data.SecretRef, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return data.SecretRef{}, err
	}
	defer clear(raw)
	return m.Store.Write(ctx, tx, data.SecretWrite{Use: m.Use, Item: item, Plain: raw})
}

// changeValue 受理更正时同步查重，异人或已核别名关系不完整则整笔回滚。
func (m ProfileMaterials) changeValue(ctx context.Context, tx *ent.Tx, w data.SecretWrite) (data.SecretRef, error) {
	ref, err := m.writeValue(ctx, tx, w)
	if err != nil || w.Item != "ID" {
		return ref, err
	}
	a := data.ProfileAdoption{Keys: m.Store.Keys, Tenant: m.Use.Tenant, Person: m.Use.Person, Secret: ref.ID, Field: w.Item}
	if err = a.RequireDocumentOwner(ctx, tx); err != nil {
		return data.SecretRef{}, err
	}
	return ref, nil
}
