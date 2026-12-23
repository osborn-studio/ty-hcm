// Package scanner 共享保存目录扫描：递归收集扩展名命中且已静置稳定的候选文件。
// OTOsuite 仅在 Ctrl+S/退出时一次写成落盘，mtime 距今 ≥ stableAge 视为写入完成，避免抓到半个文件。
package scanner

import (
	"io/fs"
	"path/filepath"
	"strings"
	"time"
)

// Candidate 一个待上传候选文件
type Candidate struct {
	Path    string    // 文件绝对路径
	Size    int64     // 文件字节数
	ModTime time.Time // 文件修改时间
}

// Scan 递归扫描 dir，返回扩展名命中、已静置稳定、大小合法的候选文件。
// 超过 maxSize 的文件路径归入 oversized 由调用方告警（每轮重复 WARN 属已知取舍，供现场运维发现）。
// mtime 在未来（设备时钟回拨）时 now-mtime 为负、小于 stableAge，自然按未稳定跳过，时钟恢复后自动补采。
func Scan(dir string, exts []string, stableAge time.Duration, maxSize int64, now time.Time) (ok []Candidate, oversized []string, err error) {
	// 扩展名集合（统一小写，不区分大小写匹配）
	extSet := map[string]struct{}{}
	for _, e := range exts {
		extSet[strings.ToLower(e)] = struct{}{}
	}
	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		// 目录本身跳过，继续递归
		if d.IsDir() {
			return nil
		}
		// 扩展名过滤
		if _, hit := extSet[strings.ToLower(filepath.Ext(path))]; !hit {
			return nil
		}
		// 取文件属性，文件可能刚被删除，跳过本轮
		info, statErr := d.Info()
		if statErr != nil {
			return nil
		}
		// 空文件跳过；未静置稳定（含未来 mtime）跳过，下轮再看
		if info.Size() == 0 || now.Sub(info.ModTime()) < stableAge {
			return nil
		}
		// 超限文件归入 oversized 供调用方 WARN
		if info.Size() > maxSize {
			oversized = append(oversized, path)
			return nil
		}
		ok = append(ok, Candidate{Path: path, Size: info.Size(), ModTime: info.ModTime()})
		return nil
	})
	return ok, oversized, err
}
