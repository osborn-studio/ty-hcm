// 进程装配时一次装入企业密钥簿。配置、文件名、原始字节与校验细节均不进入响应或日志。
package data

import (
	"context"
	"encoding/json/v2"
	"io"
	"os"
	"path/filepath"
	"slices"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per/envelope"
)

// PersonnelKeys 企业间隔离，密钥簿仅由 0019 进行版本校验与受控退役。
type PersonnelKeys struct{ tenants map[int64]*SecretKeys } // 以受控企业号索引。

// personnelKeyFileRow 同一登记中的版本、密钥与既有核验值必须同时有效。
type personnelKeyFileRow struct {
	Item                  string // 受控资料类别。
	envelope.EnvelopeKeys        // 库外独立核准的版本及凭据。
}

// InstalledPersonnelKeys 只由正式装配调用。缺失和加载失败只停用需要密封的业务。
func InstalledPersonnelKeys() *PersonnelKeys {
	v, err := LoadPersonnelKeys(os.Getenv("PLAT_PER_KEYS_FILE"))
	if err != nil {
		return &PersonnelKeys{}
	}
	return v
}

// LoadPersonnelKeys 校验私有文件、禁止未知字段与重复成员，任一行出错即整份拒绝。
func LoadPersonnelKeys(path string) (*PersonnelKeys, error) {
	body, err := privateKeyFile(path)
	defer clear(body)
	if err != nil {
		return nil, errSecret
	}
	var rows []personnelKeyFileRow
	err = json.Unmarshal(body, &rows, json.RejectUnknownMembers(true))
	defer clear(rows)
	if err != nil || len(rows) == 0 {
		return nil, errSecret
	}
	return registeredKeys(rows)
}

// privateKeyFile 要求绝对路径、普通私有文件。打开后复核身份防止路径被调换。
func privateKeyFile(path string) ([]byte, error) {
	if !filepath.IsAbs(path) {
		return nil, errSecret
	}
	original, err := os.Lstat(path)
	if err != nil || !original.Mode().IsRegular() || original.Mode().Perm()&0077 != 0 {
		return nil, errSecret
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, errSecret
	}
	// 针对同一描述符核实实际受限文件，拒绝过长或不完整读取。
	defer func() { _ = f.Close() }()
	return readPrivateKeys(f, original)
}

// readPrivateKeys 限定内存并检查读取期间文件长度未变。
func readPrivateKeys(f *os.File, original os.FileInfo) ([]byte, error) {
	const limit = 1 << 20
	info, err := f.Stat()
	if err != nil || !os.SameFile(info, original) || info.Mode().Perm()&0077 != 0 || info.Size() > limit {
		return nil, errSecret
	}
	body, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(body) > limit || int64(len(body)) != info.Size() {
		return body, errSecret
	}
	return body, nil
}

// registeredKeys 逐企业复用校验入口，禁止多个企业复用密封密钥。
func registeredKeys(rows []personnelKeyFileRow) (*PersonnelKeys, error) {
	groups := keyGroups{}
	defer groups.clear()
	seen := map[[32]byte]bool{}
	defer clear(seen)
	for _, r := range rows {
		if seen[r.SealKey] {
			return nil, errSecret
		}
		seen[r.SealKey] = true
		groups[r.Tenant] = append(groups[r.Tenant], SecretKey{Item: r.Item, Keys: r.EnvelopeKeys})
	}
	return groups.validate()
}

// keyGroups 暂存每个企业的独立登记。
type keyGroups map[int64][]SecretKey

// clear 无论注册是否成功都清空临时凭据。
func (groups keyGroups) clear() {
	for _, g := range groups {
		clear(g)
	}
}

// validate 不返回部分有效的企业簿。
func (groups keyGroups) validate() (*PersonnelKeys, error) {
	v := &PersonnelKeys{tenants: map[int64]*SecretKeys{}}
	for id, group := range groups {
		ring, err := NewSecretKeys(group)
		if err != nil {
			return nil, errSecret
		}
		v.tenants[id] = ring
	}
	return v, nil
}

// Tenant 由登录态给出企业号，未配置时不得借用其他企业。
func (v *PersonnelKeys) Tenant(tenant int64) *SecretKeys {
	if v == nil {
		return nil
	}
	return v.tenants[tenant]
}

// Tenants 返回已登记密钥的企业号，后台任务只处理这些企业。
func (v *PersonnelKeys) Tenants() []int64 {
	if v == nil {
		return nil
	}
	ids := make([]int64, 0, len(v.tenants))
	for id := range v.tenants {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

// Reader 明确指定历史版本。版本零仅用于查当前已登记设施。
func (v *PersonnelKeys) Reader(tenant int64, item string, version int32) *envelope.Envelope {
	k := v.Tenant(tenant)
	if k == nil {
		return nil
	}
	k.mu.RLock()
	defer k.mu.RUnlock()
	if version == 0 {
		version = k.active[item]
	}
	return k.versions[item][version]
}

// Writer 已有上游业务锁，在本次事务核对退钥互斥与数据库中更高写入版。
func (v *PersonnelKeys) Writer(ctx context.Context, tx *ent.Tx, tenant int64, item string) (*envelope.Envelope, error) {
	k := v.Tenant(tenant)
	if tx == nil || k == nil || k.guardWriter(ctx, tx, tenant, item) != nil {
		return nil, errSecret
	}
	return v.Reader(tenant, item, 0), nil
}
