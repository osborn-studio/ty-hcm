// Package directory 接入 Holo 的组织、岗位、用户和权限目录。
package directory

import (
	"errors"
	api "go-wind-admin/api/gen/go/identity/service/v1"
	"slices"
	"strings"
	"time"
)

var (
	ErrInvalid   = errors.New("directory: invalid input")                // 字段不合法
	ErrConflict  = errors.New("directory: concurrent edit or duplicate") // 编辑冲突
	ErrForbidden = errors.New("directory: denied")                       // 操作不允许
	ErrNotFound  = errors.New("directory: unavailable object")           // 不可见对象
	ErrInUse     = errors.New("directory: active references")            // 仍在使用
)

// Operation 只允许从服务端创建写入上下文。
type Operation struct {
	KeepManaged   bool               // 组合编辑中的受管关系由分配服务处理
	At            time.Time          // 组合办理时由同一数据库快照指定
	BookID        int64              // 选中账套
	ActorEpoch    int64              // 操作人身份代次
	ActorMemberID uint32             // 操作人成员
	RootID        uint32             // 核准根编号
	Workspace     bool               // 进入整合模式后，由原账户流程管理启停
	TenantID      uint32             // 认证企业
	ActorID       uint32             // 操作者
	ID            uint32             // 更新对象，零为新建
	Admin         bool               // 是否有有效管理资格
	Codes         []string           // 当前可用权限
	Orgs          map[uint32]bool    // 可以增减归属的组织，空值表示不按本人限制
	PasswordHash  string             // 仅开户短暂持有
	Mask          []string           // 明确更新的字段
	Data          *api.DirectoryItem // 输入数据
}

// Has 防止局部保存清空无关的关联。
func (o *Operation) Has(key string) bool { return o.ID == 0 || slices.Contains(o.Mask, key) }

// Allowed 菜单查看和维护动作必须同时有效。
func Allowed(codes []string, kind string, write bool) bool {
	prefix := "directory:" + kind + ":"
	return slices.Contains(codes, prefix+"read") && (!write || slices.Contains(codes, prefix+"write"))
}

// pageRows 只分页已完成权限过滤和排序的结果。
func pageRows(items []*api.DirectoryItem, q *api.DirectoryQuery) *api.DirectoryList {
	out := &api.DirectoryList{Items: items, Total: uint64(len(items))}
	if q.All {
		return out
	}
	size := uint64(q.PageSize)
	if size == 0 {
		size = 20
	}
	// 使用加宽乘法和边界保护，越过末页只返回空切片。
	start := min(uint64(max(1, q.Page)-1)*size, out.Total)
	out.Items = items[start:min(start+size, out.Total)]
	return out
}

// editableFields 目标资源的显式写入白名单。
var editableFields = map[string]string{
	"org":      "parentId name code status type sortOrder leaderId description isLegalEntity registrationNumber taxId address phone email",
	"position": "name code status type sortOrder orgUnitId headcount description",
	"role":     "name code status sortOrder description permissionIds",
	"user":     "realname phone email status orgUnitIds positionIds primaryPositionId roleIds description",
}

// validateChange 禁止用编辑路径创建对象，禁止在更新中携带新凭据。
func validateChange(kind string, in *api.DirectoryChange) error {
	if in == nil || in.Data == nil || in.Data.Id != 0 || !validKey(in.RequestKey) {
		return ErrInvalid
	}
	if in.Id == 0 {
		if len(in.UpdateMask) > 0 || in.ExpectedVersion != "" {
			return ErrInvalid
		}
		return nil
	}
	// 唯一有效更新须指明字段和原版本。
	if len(in.UpdateMask) == 0 || in.ExpectedVersion == "" || in.Data.Password != "" {
		return ErrInvalid
	}
	return validateMask(editableFields[kind], in.UpdateMask)
}

// validateMask 只允许修改目标资源的显式字段。
func validateMask(fields string, mask []string) error {
	allowed := strings.Fields(fields)
	for _, key := range mask {
		if !slices.Contains(allowed, key) {
			return ErrInvalid
		}
	}
	return nil
}

// validKey 只接收可见的请求标识。
func validKey(key string) bool {
	return len(key) > 0 && len(key) <= 128 && strings.IndexFunc(key, func(r rune) bool { return r < 33 || r > 126 }) < 0
}
