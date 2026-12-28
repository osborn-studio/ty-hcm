// 只在原单和本代经办或核对权限已核实后，按核对命令和说明引用成对取回。
package perstore

import (
	"context"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	k "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// NameNotes 只认调用事务在本单取得的说明引用及原始命令，不接受客户端密文号。
func NameNotes(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket, refs map[int64]int64) (map[int64]string, error) {
	ids := make([]int64, 0, len(refs))
	for id := range refs {
		ids = append(ids, id)
	}
	uses, err := tx.HcmPerRetention.Query().Where(u.TenantID(d.TenantID), u.BookID(d.BookID), u.SecretIDIn(ids...), u.State("OPEN")).All(ctx)
	if err != nil || len(uses) != len(ids) {
		return nil, roles.ErrConflict
	}
	for _, v := range uses {
		if v.ScopeKey != fmt.Sprintf("%s/%d", decisionReason, refs[v.SecretID]) {
			return nil, roles.ErrConflict
		}
	}
	// 原件封闭、已清除或用途不一致时不再交付。
	rows, err := tx.HcmPerSecret.Query().Where(k.TenantID(d.TenantID), k.IDIn(ids...), k.Item(decisionReason), k.EraseState("OPEN"), k.PurgedAtIsNil()).ForShare().All(ctx)
	if err != nil || len(rows) != len(ids) {
		return nil, roles.ErrConflict
	}
	return readNameNotes(Vault(ctx), rows, refs)
}

// readNameNotes 同一批只使用原事务中的企业密钥簿。
func readNameNotes(v EnterpriseVault, rows []*ent.HcmPerSecret, refs map[int64]int64) (map[int64]string, error) {
	out := map[int64]string{}
	for _, r := range rows {
		note, err := openNameNote(v, r, refs[r.ID])
		if err != nil {
			return nil, err
		}
		out[r.ID] = note
	}
	return out, nil
}

// openNameNote 核验原密文、用途和版本后只将说明交给上层受控详情。
func openNameNote(v EnterpriseVault, r *ent.HcmPerSecret, command int64) (string, error) {
	if v == nil || r.CommandID == nil || *r.CommandID != command || r.Cipher == nil || digest(*r.Cipher) != r.Digest {
		return "", roles.ErrConflict
	}
	key := v.Reader(r.TenantID, r.Item, r.KeyVersion)
	if key == nil {
		return "", ErrVaultUnavailable
	}
	ref := per.SecretRef{Tenant: r.TenantID, UID: r.UID, Item: r.Item, Version: r.KeyVersion}
	raw, err := key.Open(ref, *r.Cipher)
	defer clear(raw)
	if err != nil || len(raw) == 0 {
		return "", roles.ErrConflict
	}
	return string(raw), nil
}
