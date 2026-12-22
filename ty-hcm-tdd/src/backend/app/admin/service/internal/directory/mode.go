// 区分原平台、纯目录和整合实例。模式由进程启动参数决定，用户请求不能切换。
package directory

import (
	"go-wind-admin/app/admin/service/internal/bookopening"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/identity"
)

// Mode 互斥的服务装配模式。
type Mode uint8

const (
	LegacyMode    Mode = iota // 原有平台兼容验证
	DirectoryMode             // Holo 通用验收
	WorkspaceMode             // 用户与角色管理统一入口
	BooksMode                 // 单树多账套
)

// NewWithMode 沿用原有存储和会话，在 Wire 装配时固定运行边界。
func NewWithMode(db *ent.Client, auth *identity.Manager, mode Mode) *Store {
	s := New(db, auth, mode == DirectoryMode || mode == WorkspaceMode || mode == BooksMode)
	s.Workspace = mode == WorkspaceMode || mode == BooksMode
	if mode == BooksMode {
		auth.EnableBookSelection()
		s.Books = bookopening.New(db)
	}
	return s
}
