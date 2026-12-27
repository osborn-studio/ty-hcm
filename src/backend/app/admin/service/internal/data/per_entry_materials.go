// 依赖是否装配与材料是否齐备分开判定，不对外提供具体密钥和保留信息。
package data

// EntryMaterials 检查本企业受控用途可用，具体期限和授权仍在业务锁内重查。
func (r SecretRepo) EntryMaterials(tenant int64, items ...string) error {
	if r.DB == nil || r.Keys == nil || r.Keys.tenant != tenant || r.Uses.Clock == nil || r.Uses.Scopes == nil {
		return errSecretFault
	}
	r.Keys.mu.RLock()
	defer r.Keys.mu.RUnlock()
	for _, item := range items {
		if r.Keys.active[item] <= 0 || item == "TEMP" && r.Jobs.WithParts == nil {
			return errSecretFault
		}
	}
	return nil
}
