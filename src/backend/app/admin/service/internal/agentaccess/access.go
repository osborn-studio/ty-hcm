// Package agentaccess AI 工具用个人令牌读取时，令牌检查和取数两边共用的约定。
package agentaccess

import (
	"context"
	"net/http"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/identity"
)

// Scope 令牌能读的一项内容。
type Scope string

// 首批只有这四项，新增前要先改接口约定。
const (
	ProfileSelf  Scope = "profile:self"  // 本人资料
	TodoSelf     Scope = "todo:self"     // 本人待办
	OrgRead      Scope = "org:read"      // 组织
	PositionRead Scope = "position:read" // 岗位
)

// Grant 一次请求核出的只读身份。两项都按这个人现在的权限得出，不沿用签发时的结果。
type Grant struct {
	Actor   identity.Actor        // 已选定令牌绑定的账套。本人资料不看账套，此时 BookID 为零
	Profile identity.ProfileScope // 只供读取本人资料
}

// Reader 在已核过身份的只读快照里取数。不能写库，也不能自己另开连接。
type Reader func(context.Context, *ent.Client, Grant) error

// Session 由令牌一侧实现：核对请求里的令牌和范围，再在同一只读快照里执行读取。
// 读取结束后再核一遍，途中被撤销时返回错误，调用方不得输出已取到的内容。
type Session interface {
	Read(r *http.Request, need Scope, read Reader) error
}
