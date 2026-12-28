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

// InitializePersonnelKeyChecks 读取受控私有密钥文件，仅为本企业未登记校验值的行生成既有校验值；
// 已登记但错配、使用重复密钥、宽权限或非普通文件时整份拒绝且不改文件。
func InitializePersonnelKeyChecks(path string, tenant int64) (KeyCheckInitReport, error) {
	if tenant <= 0 || !filepath.IsAbs(path) {
		return KeyCheckInitReport{}, errSecret
	}
	// 锁文件与登记分离，原子替换不会改变其他进程等待的锁对象。
	lock, err := lockKeyRegistry(path + ".lock")
	if err != nil {
		return KeyCheckInitReport{}, errSecret
	}
	defer func() { _ = lock.Close() }()
	return initializeLockedKeys(path, tenant)
}

// initializeLockedKeys 取锁后才读最新登记，跨企业全局校验和本企业写回都在同一临界区。
func initializeLockedKeys(path string, tenant int64) (KeyCheckInitReport, error) {
	var report KeyCheckInitReport
	rows, err := readKeyRows(path)
	defer clear(rows)
	if err != nil {
		// 无法读取私有文件时不得回退到其他密钥来源。
		return report, errSecret
	}
	changed, err := fillKeyChecks(rows, tenant, &report)
	if err != nil {
		return KeyCheckInitReport{}, err
	}
	if changed {
		if err = writeKeyFile(path, rows); err != nil {
			return KeyCheckInitReport{}, err
		}
	}
	return report, nil
}

// readKeyRows 从私有普通文件严格解码整份密钥登记。
func readKeyRows(path string) ([]personnelKeyFileRow, error) {
	body, err := privateKeyFile(path)
	defer clear(body)
	if err != nil {
		return nil, errSecret
	}
	var rows []personnelKeyFileRow
	err = json.Unmarshal(body, &rows, json.RejectUnknownMembers(true))
	if err != nil || len(rows) == 0 {
		return nil, errSecret
	}
	return rows, nil
}

// validateKeyRows 复用正式密钥登记校验，禁止重复密钥或冲突校验值。
func validateKeyRows(rows []personnelKeyFileRow) error {
	if _, err := registeredKeys(rows); err != nil {
		return errSecret
	}
	return nil
}

// fillKeyChecks 仅在临时副本补全其他企业以校验全局重复和错配，原登记只更新本企业。
func fillKeyChecks(rows []personnelKeyFileRow, tenant int64, report *KeyCheckInitReport) (bool, error) {
	checked := append([]personnelKeyFileRow(nil), rows...)
	defer clear(checked)
	for i := range checked {
		var other KeyCheckInitReport
		target := &other
		if checked[i].Tenant == tenant {
			target = report
		}
		changed, err := fillKeyCheck(&checked[i], target)
		if err != nil {
			return false, err
		}
		// 不统计、不写回其他企业的任何校验值。
		if changed && checked[i].Tenant == tenant {
			rows[i] = checked[i]
		}
	}
	return report.Initialized > 0, validateKeyRows(checked)
}

// fillKeyCheck 只补齐缺失或全零的校验值，已存在但与实际密钥不匹配时拒绝。
func fillKeyCheck(row *personnelKeyFileRow, report *KeyCheckInitReport) (bool, error) {
	var zero [32]byte
	current := row.EnvelopeKeys
	seal, match := current.Checks()
	// 先验证原始密钥本身，再判断文件中的校验值。
	if err := checkKeyPair(current, seal, match); err != nil {
		return false, err
	}
	if current.SealCheck != zero && current.SealCheck != seal || current.MatchCheck != zero && current.MatchCheck != match {
		return false, errSecret
	}
	if current.SealCheck == zero || current.MatchCheck == zero {
		row.SealCheck, row.MatchCheck = seal, match
		report.Initialized++
		return true, nil
	}
	// 原本完整且匹配的登记保持原字节语义，不重新计算密钥。
	report.Unchanged++
	return false, nil
}

// checkKeyPair 复用已有信封校验入口核对企业、版本和两把独立密钥。
func checkKeyPair(key envelope.EnvelopeKeys, seal, match [32]byte) error {
	_, err := envelope.NewEnvelope(envelope.EnvelopeKeys{Tenant: key.Tenant, Version: key.Version,
		SealKey: key.SealKey, MatchKey: key.MatchKey, SealCheck: seal, MatchCheck: match})
	if err != nil {
		return errSecret
	}
	return nil
}

// writeKeyFile 以同目录私有临时文件原子替换，拒绝覆盖读取后变更的路径。
func writeKeyFile(path string, rows []personnelKeyFileRow) error {
	raw, err := json.Marshal(rows)
	if err != nil {
		return errSecret
	}
	defer clear(raw)
	return replaceKeyFile(path, raw)
}

// replaceKeyFile 写入临时私有文件并核对原路径后原子替换。
func replaceKeyFile(path string, raw []byte) error {
	original, err := keyTarget(path)
	if err != nil {
		return err
	}
	temp, name, err := createKeyTemp(path)
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(name) }()
	if err = writeKeyTemp(temp, raw); err != nil {
		return err
	}
	// 替换前路径被调换或放宽权限时放弃写入。
	current, err := keyTarget(path)
	if err != nil || !os.SameFile(original, current) {
		return errSecret
	}
	if err = os.Rename(name, path); err != nil {
		return errSecret
	}
	return nil
}

// keyTarget 再次核验目标仍是原私有普通文件，不跟随链接改写其他位置。
func keyTarget(path string) (os.FileInfo, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return nil, errSecret
	}
	return info, nil
}

// createKeyTemp 新建同目录临时文件并在写入前收紧权限。
func createKeyTemp(path string) (*os.File, string, error) {
	temp, err := os.CreateTemp(filepath.Dir(path), ".per-keys-*")
	if err != nil {
		return nil, "", errSecret
	}
	if err = temp.Chmod(0600); err != nil {
		_ = temp.Close()
		_ = os.Remove(temp.Name())
		return nil, "", errSecret
	}
	return temp, temp.Name(), nil
}

// writeKeyTemp 写入完整并按需落盘，关闭后替换目标。
func writeKeyTemp(temp *os.File, raw []byte) error {
	if _, err := temp.Write(raw); err != nil {
		_ = temp.Close()
		return errSecret
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return errSecret
	}
	if err := temp.Close(); err != nil {
		return errSecret
	}
	return nil
}
