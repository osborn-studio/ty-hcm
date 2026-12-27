// 密钥校验值初始化复用既有密钥登记格式，只补齐库外文件中尚未登记的校验值。
package data

import (
	"encoding/json/v2"
	"os"
	"path/filepath"

	"go-wind-admin/app/admin/service/internal/per/envelope"
)

// KeyCheckInitReport 只返回初始化计数，不包含任何密钥、用途或校验值内容。
type KeyCheckInitReport struct {
	Initialized int // 本次补齐校验值的登记行数。
	Unchanged   int // 原本已有且匹配校验值的登记行数。
}

// InitializePersonnelKeyChecks 读取受控私有密钥文件，为未登记校验值的行生成既有校验值；
// 已登记但错配、使用重复密钥、宽权限或非普通文件时整份拒绝且不改文件。
func InitializePersonnelKeyChecks(path string) (KeyCheckInitReport, error) {
	var report KeyCheckInitReport
	body, err := privateKeyFile(path)
	defer clear(body)
	if err != nil {
		// 无法读取私有文件时不得回退到其他密钥来源。
		return report, errSecret
	}
	var rows []personnelKeyFileRow
	err = json.Unmarshal(body, &rows, json.RejectUnknownMembers(true))
	defer clear(rows)
	if err != nil || len(rows) == 0 {
		return report, errSecret
	}
	changed, err := fillKeyChecks(rows, &report)
	if err != nil {
		return KeyCheckInitReport{}, err
	}
	// 任一企业、用途或版本重复都在写回前整份拒绝。
	if _, err = registeredKeys(rows); err != nil {
		return KeyCheckInitReport{}, errSecret
	}
	if changed {
		if err = writeKeyFile(path, rows); err != nil {
			return KeyCheckInitReport{}, err
		}
	}
	return report, nil
}

// fillKeyChecks 只补齐缺失或全零的校验值，已存在但与实际密钥不匹配时拒绝。
func fillKeyChecks(rows []personnelKeyFileRow, report *KeyCheckInitReport) (bool, error) {
	var zero [32]byte
	changed := false
	for i := range rows {
		current := rows[i].EnvelopeKeys
		seal, match := current.Checks()
		// 先验证原始密钥本身，再判断文件中的校验值。
		if _, err := envelope.NewEnvelope(envelope.EnvelopeKeys{Tenant: current.Tenant, Version: current.Version,
			SealKey: current.SealKey, MatchKey: current.MatchKey, SealCheck: seal, MatchCheck: match}); err != nil {
			return false, errSecret
		}
		if current.SealCheck != zero && current.SealCheck != seal || current.MatchCheck != zero && current.MatchCheck != match {
			return false, errSecret
		}
		if current.SealCheck == zero || current.MatchCheck == zero {
			rows[i].SealCheck, rows[i].MatchCheck = seal, match
			report.Initialized++
			changed = true
			continue
		}
		// 原本完整且匹配的登记保持原字节语义，不重新计算密钥。
		report.Unchanged++
	}
	return changed, nil
}

// writeKeyFile 以同目录私有临时文件原子替换，拒绝覆盖读取后变更的路径。
func writeKeyFile(path string, rows []personnelKeyFileRow) error {
	raw, err := json.Marshal(rows)
	if err != nil {
		return errSecret
	}
	defer clear(raw)
	// 再次核验目标仍是原私有普通文件，不跟随链接改写其他位置。
	before, err := os.Lstat(path)
	if err != nil || !before.Mode().IsRegular() || before.Mode().Perm()&0077 != 0 {
		return errSecret
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".per-keys-*")
	if err != nil {
		return errSecret
	}
	name := temp.Name()
	defer os.Remove(name)
	// 临时文件在建好即收紧权限，写入完整并落盘后才替换。
	if err = temp.Chmod(0600); err != nil {
		_ = temp.Close()
		return errSecret
	}
	if _, err = temp.Write(raw); err != nil {
		_ = temp.Close()
		return errSecret
	}
	if err = temp.Sync(); err != nil {
		_ = temp.Close()
		return errSecret
	}
	if err = temp.Close(); err != nil {
		return errSecret
	}
	after, err := os.Lstat(path)
	if err != nil || !os.SameFile(before, after) || after.Mode().Perm()&0077 != 0 {
		return errSecret
	}
	if err = os.Rename(name, path); err != nil {
		return errSecret
	}
	return nil
}
