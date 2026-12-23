// Package ledger 已上传台账：以文件内容哈希为键的本地去重记账，
// 临时文件 + rename 原子落盘防断电写坏；损坏时备份 .corrupt 后按空台账启动。
package ledger

import (
	"encoding/json"
	"fmt"
	"os"
	"time"
)

// Entry 一条已上传记录
type Entry struct {
	FileName   string    `json:"fileName"`   // 原始文件名（仅供人工排查）
	UploadedAt time.Time `json:"uploadedAt"` // 上传成功时间
}

// Ledger 已上传台账：hash → Entry。非并发安全，由单 goroutine 的采集循环独占使用。
type Ledger struct {
	path    string           // 台账文件路径
	entries map[string]Entry // 哈希 → 记录
}

// Open 打开台账文件：不存在按空台账；损坏则备份 .corrupt 后按空台账启动。
func Open(path string) (*Ledger, error) {
	l := &Ledger{path: path, entries: map[string]Entry{}}
	// 读取现有台账，不存在视为空
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return l, nil
	}
	if err != nil {
		return nil, fmt.Errorf("读取台账失败: %w", err)
	}
	// 解析台账内容
	if len(data) > 0 {
		if err := json.Unmarshal(data, &l.entries); err != nil {
			// 台账损坏不阻塞采集（否则 Windows 服务将永久起不来）：
			// 备份损坏文件后按空台账启动；已上传文件会重传一轮，
			// 由服务端哈希去重（duplicated=true）兜底并重新记账（R5 双层去重）。
			_ = os.Rename(path, path+".corrupt")
			l.entries = map[string]Entry{}
		}
	}
	return l, nil
}

// Has 判断哈希是否已记账
func (l *Ledger) Has(hash string) bool {
	_, ok := l.entries[hash]
	return ok
}

// MarkUploaded 记账并原子落盘（临时文件 + rename）
func (l *Ledger) MarkUploaded(hash, fileName string) error {
	// 更新内存台账
	l.entries[hash] = Entry{FileName: fileName, UploadedAt: time.Now()}
	// 序列化为带缩进 JSON 便于人工排查
	data, err := json.MarshalIndent(l.entries, "", "  ")
	if err != nil {
		return err
	}
	// 临时文件 + rename 原子落盘，防断电写坏台账
	tmp := l.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("写台账临时文件失败: %w", err)
	}
	if err := os.Rename(tmp, l.path); err != nil {
		return fmt.Errorf("台账落盘失败: %w", err)
	}
	return nil
}
