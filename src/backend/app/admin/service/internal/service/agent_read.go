// AI 工具的四个只读接口在这里装配，取数规则全部来自网页已有的实现。
package service

import (
	"context"
	"net/http"

	"go-wind-admin/app/admin/service/internal/agentaccess"
	"go-wind-admin/app/admin/service/internal/agentread"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/snapshotread"
)

// NewAgentReads 把本人资料、待办、组织、岗位四个只读接口合成一个处理程序，启动时建一次。
//
// s 必须已经设好 Database，session 打开只读事务时要用同一个数据库客户端。
// 处理程序按完整地址匹配，挂载时不要去掉 /agent/v1 前缀。总开关、请求编号、超时、异常恢复和运行日志由挂载处负责。
func NewAgentReads(s *Platform, session agentaccess.Session) http.Handler {
	snapshotread.Install(s.Database)
	return agentread.New(session, s.pendingWork)
}

// pendingWork 和网页工作台共用同一批名额，用满时请对方稍后再试。
func (s *Platform) pendingWork(ctx context.Context, db *ent.Client, a identity.Actor) (directory.PendingWork, error) {
	if !takePersonnelSlot(personnelSlots) {
		return directory.PendingWork{}, agentaccess.ErrBusy
	}
	defer func() { <-personnelSlots }()
	// 只读接口不接触网页令牌，也用不到配置资格。
	return s.deskRules(s.workflowFor(a, "PER", "")).PendingWork(ctx, db)
}
