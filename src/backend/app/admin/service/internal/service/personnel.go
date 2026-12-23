// 仅从当前 HTTP 会话查询人员能力，拒绝额外身份参数。
package service

import (
	"context"
	"io"
	"log"

	khttp "github.com/go-kratos/kratos/v2/transport/http"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/roles"
)

// personnelSlots 限制进程内同时进行的人员授权核验数，避免堆积等待账套锁。
// 容量按 PRD 的五十并发取值，满载后的请求仍立即以 PER_BUSY 拒绝。
var personnelSlots = make(chan struct{}, 50)

// takePersonnelSlot 容量用尽时交由客户端稍后重试。
func takePersonnelSlot(slots chan struct{}) bool {
	select {
	case slots <- struct{}{}:
		return true
	default:
		return false
	}
}

// PersonnelCapabilities 不回显任何请求参数或账号，依赖当前选账状态。
func (s *Platform) PersonnelCapabilities(ctx context.Context, _ *api.Empty) (*api.PersonnelCapabilitiesReply, error) {
	log.Print("【员工与任职-能力查询】请求={}")
	if !takePersonnelSlot(personnelSlots) {
		return nil, personnelFailure(errPERBusy)
	}
	defer func() { <-personnelSlots }()
	return s.checkPersonnel(ctx)
}

// checkPersonnel 以实际请求和有效会话校验访问资格。
func (s *Platform) checkPersonnel(ctx context.Context) (*api.PersonnelCapabilitiesReply, error) {
	a, err := s.auth.Resolve(ctx, token(ctx))
	if err != nil {
		return nil, personnelFailure(err)
	}
	// Proto 空请求可能忽略未知键，必须核对原始查询串。
	if !emptyPersonnelRequest(ctx) {
		return nil, personnelFailure(roles.ErrInvalid)
	}
	// 每次重验所有来源，不能从角色名或前次响应恢复能力。
	access := directory.SelfAccess{Store: s.roles, User: a}
	read := access.Personnel
	// 旧客户端沿用原通用能力。
	if s.Workspace() && personnelEntryV1(ctx) {
		read = access.PersonnelEntry
	}
	out, err := read(ctx)
	if err != nil {
		return nil, personnelFailure(err)
	}
	return out, nil
}

// emptyPersonnelRequest 兼容平台将空入参序列化为 null 的调用，拒绝正文中的身份覆盖。
func emptyPersonnelRequest(ctx context.Context) bool {
	r, ok := khttp.RequestFromServerContext(ctx)
	if !ok || r.URL.RawQuery != "" {
		return false
	}
	// 限读五字节即可识别空正文、完整 null 以及多余内容。
	if r.Body == nil {
		return true
	}
	data, err := io.ReadAll(io.LimitReader(r.Body, 5))
	return err == nil && (len(data) == 0 || string(data) == "null")
}
