// Package rolepolicy 在已核准的企业角色事务中处理各账套独立的业务权限上限。
package rolepolicy

import (
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"time"
)

// Query 操作者、覆盖账套和判定时刻由事务管理层提供。
type Query struct {
	TenantID            uint32    // 当前企业
	UserID              uint32    // 实际操作账号
	RoleID              uint32    // 目标角色编号
	BookIDs             []int64   // 已校验企业级管理权的相关启用账套
	At                  time.Time // 取得锁后的统一时刻
	Reason              string    // 核准变更依据
	ExpectedFingerprint string    // 提交时由预览层传入已确认的快照
}

// Rule 只接收核准目录中的稳定键，不接受自报资源、菜单或人员。
type Rule struct {
	BookID        int64     `json:"bookId,string"` // 账套编号
	SourceVersion string    `json:"sourceVersion"` // 目录版本
	ItemID        string    `json:"itemId"`        // 事项编号
	ObjectIDs     []string  `json:"objectIds"`     // 本事项内完整的对象编号
	Until         time.Time `json:"until"`         // 角色上限截止时刻，不含
}

// Catalog 目录仅公开本操作人有权转授的业务项。
type Catalog struct {
	BookID        int64               `json:"bookId,string"` // 账套编号
	SourceVersion string              `json:"sourceVersion"` // 核准目录版本
	Items         []scopecatalog.Item `json:"items"`         // 可选事项与完整对象
}

// View 当前模板快照与复制时可带入的业务项分开返回。
type View struct {
	Catalogs    []Catalog `json:"catalogs"`    // 可转授目录
	Current     []Rule    `json:"current"`     // 当前可核对的上限
	Copyable    []Rule    `json:"copyable"`    // 可带入新角色草稿的有效项
	Fingerprint string    `json:"fingerprint"` // 供锁内复核的业务依赖摘要
}
