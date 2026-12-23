//go:build perlive && linux

// 本文件备份并复制本次合成材料和来源，拒绝符号链接、越界及空文件。
package server_test

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// perRestoreRecoveredFiles 保存服务切换所需的新目录及非敏感文件数。
type perRestoreRecoveredFiles struct {
	material string // 独立恢复附件目录
	source   string // 独立恢复来源目录
	count    int    // 两类文件的总数
}

// perRestoreFileSet 以相对路径和摘要证明备份与恢复树完全对应。
type perRestoreFileSet struct {
	digests map[string][sha256.Size]byte // 每个非空文件的相对路径及内容摘要
}

// perRestoreCopier 只遍历一个已核验源根和一个全新目标根。
type perRestoreCopier struct {
	source string                       // 本次合成文件源根
	dest   string                       // 本次新建目标根
	files  map[string][sha256.Size]byte // 已逐字节核对的文件摘要
}

// perRestoreBackupFiles 先备份两棵文件树，再复制到独立恢复目录。
func perRestoreBackupFiles(t *testing.T) perRestoreRecoveredFiles {
	t.Helper()
	backup, restored := t.TempDir(), t.TempDir()
	material := perRestoreCopyPair(t, os.Getenv("PLAT_PER_MATERIAL_DIR"),
		filepath.Join(backup, "material"), filepath.Join(restored, "material"))
	source := perRestoreCopyPair(t, os.Getenv("PLAT_PER_SOURCE_DIR"),
		filepath.Join(backup, "source"), filepath.Join(restored, "source"))
	return perRestoreRecoveredFiles{material: filepath.Join(restored, "material"),
		source: filepath.Join(restored, "source"), count: len(material.digests) + len(source.digests)}
}

// perRestoreCopyPair 逐字节核对两次复制，并比较备份和恢复树的路径及摘要。
func perRestoreCopyPair(t *testing.T, source, backup, restored string) perRestoreFileSet {
	t.Helper()
	before := perRestoreCopyTree(t, source, backup)
	after := perRestoreCopyTree(t, backup, restored)
	if !maps.Equal(before.digests, after.digests) {
		t.Fatal("备份文件与恢复文件的相对路径或摘要不一致")
	}
	return after
}

// perRestoreCopyTree 拒绝非绝对源路径、符号链接根和非目录根。
func perRestoreCopyTree(t *testing.T, source, dest string) perRestoreFileSet {
	t.Helper()
	if !filepath.IsAbs(source) || !filepath.IsAbs(dest) {
		t.Fatal("文件恢复必须使用绝对路径")
	}
	info, err := os.Lstat(source)
	ensure(t, err)
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		t.Fatal("文件恢复源必须是无符号链接的真实目录")
	}
	// 目标必须全新创建，避免覆盖任何已有文件。
	ensure(t, os.Mkdir(dest, 0o700))
	copier := perRestoreCopier{source: source, dest: dest, files: map[string][sha256.Size]byte{}}
	ensure(t, filepath.WalkDir(source, copier.copy))
	if len(copier.files) == 0 {
		t.Fatal("恢复文件树必须至少包含一个非空文件")
	}
	return perRestoreFileSet{digests: copier.files}
}

// copy 拒绝每个符号链接和特殊文件，并确保相对路径不越界。
func (c *perRestoreCopier) copy(path string, entry fs.DirEntry, err error) error {
	if err != nil {
		return err
	}
	if entry.Type()&os.ModeSymlink != 0 {
		return fmt.Errorf("拒绝符号链接")
	}
	rel, target, err := perRestoreEntryTarget(c.source, c.dest, path)
	if err != nil || rel == "" {
		return err
	}
	// 目录只创建对应层级，普通文件另行逐字节复制。
	if entry.IsDir() {
		return os.Mkdir(target, 0o700)
	}
	if !entry.Type().IsRegular() {
		return fmt.Errorf("拒绝非普通文件")
	}
	return c.copyFile(path, target, rel)
}

// perRestoreEntryTarget 计算安全相对路径，根目录本身返回空相对路径。
func perRestoreEntryTarget(source, dest, path string) (string, string, error) {
	rel, err := filepath.Rel(source, path)
	if err != nil || rel == "." {
		return "", "", err
	}
	target, err := perRestoreSafeTarget(dest, rel)
	return rel, target, err
}

// perRestoreSafeTarget 同时约束相对路径及连接后的目标仍在根目录内。
func perRestoreSafeTarget(root, rel string) (string, error) {
	clean := filepath.Clean(rel)
	if filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("拒绝越界路径")
	}
	target := filepath.Join(root, clean)
	check, err := filepath.Rel(root, target)
	if err != nil || check == ".." || strings.HasPrefix(check, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("目标路径越界")
	}
	return target, nil
}

// copyFile 非空原件写出后再通过独立回读验证。
func (c *perRestoreCopier) copyFile(source, target, rel string) error {
	raw, err := perRestoreNonEmpty(source)
	if err != nil {
		return err
	}
	if err = os.WriteFile(target, raw, 0o600); err != nil {
		return err
	}
	return c.verifyCopy(target, rel, raw)
}

// perRestoreNonEmpty 只读取真实非空普通文件的内容。
func perRestoreNonEmpty(source string) ([]byte, error) {
	raw, err := os.ReadFile(source)
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("拒绝空文件")
	}
	return raw, nil
}

// verifyCopy 直接逐字节比较回读内容并记录摘要。
func (c *perRestoreCopier) verifyCopy(target, rel string, raw []byte) error {
	copied, err := os.ReadFile(target)
	if err != nil {
		return err
	}
	if !bytes.Equal(raw, copied) {
		return fmt.Errorf("复制前后字节不一致")
	}
	c.files[rel] = sha256.Sum256(copied)
	return nil
}
