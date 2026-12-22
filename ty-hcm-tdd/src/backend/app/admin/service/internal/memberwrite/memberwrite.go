// Package memberwrite 负责已核验成员角色分配及其平台投影的事务持久化。
package memberwrite

import (
	"context"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	_ "go-wind-admin/app/admin/service/internal/data/ent/runtime" // 注册 Ent 校验器和默认值。
)

// Scope 是外层已核验的一条成员数据范围。
type Scope struct {
	GrantID          int64     // 授权修订标识
	Kind, Key        string    // 范围类型及稳定键
	Group, Source    string    // 可选工资组约束及来源版本
	DateFrom, DateTo time.Time // 业务日期闭区间
}

// Input 是外层锁内验权后传入的一次成员分配变更。
type Input struct {
	TenantID, BookID                int64     // 企业及账套标识
	RoleID, MembershipID, BindingID int64     // 角色、成员及人员绑定标识
	ActorID                         int64     // 实际操作账号
	At, From, Until                 time.Time // 办理时刻及分配半开区间
	Reason                          string    // 分配依据
	Revoke                          bool      // 是否仅撤销
	Scopes                          []Scope   // 新分配的独立数据范围
}

// Apply 在调用方事务内持久化分配，新增返回分配标识，撤销返回零。
func Apply(ctx context.Context, tx *ent.Tx, in Input) (int64, error) {
	// 任何非法输入都在查询和写入之前拒绝。
	if err := validateInput(tx, in); err != nil {
		return 0, err
	}
	// 撤销只关闭旧分配，不建立新的授权。
	if in.Revoke {
		return 0, revoke(ctx, tx, in)
	}
	// 改配先关闭同账套、同成员、同角色的当前及预约段。
	if err := closeOpen(ctx, tx, in); err != nil {
		return 0, err
	}
	assignment, err := newAssignment(ctx, tx, in)
	// 分配未建立时不写关联范围。
	if err != nil {
		return 0, err
	}
	// 范围与分配使用相同的企业、账套、角色和有效期。
	if err = newScopes(ctx, tx, in, assignment.ID); err != nil {
		return 0, err
	}
	// 平台关联按所有账套的剩余开放分配汇总。
	if err = syncProjection(ctx, tx, in); err != nil {
		return 0, err
	}
	return assignment.ID, nil
}
