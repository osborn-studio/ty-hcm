// Package agentread 给 AI 工具用的四个只读接口：本人资料、本人待办、组织、岗位。
//
// 令牌、总开关、请求编号、超时、异常恢复和运行日志都不在这里处理。这里只做三件事：
// 核对参数，调用网页已有的取数函数，按接口约定挑出列明的字段。
package agentread

import (
	"context"
	"errors"
	"log"
	"net/http"
	"time"

	"go-wind-admin/app/admin/service/internal/agentaccess"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// Desk 取本人待办，由服务层提供，里面已经包含和网页相同的名额限制。
type Desk func(context.Context, *ent.Client, identity.Actor) (directory.PendingWork, error)

// route 一个地址对应的名称、范围和取数方法。
type route struct {
	label string                                                                       // 日志里的接口名
	need  agentaccess.Scope                                                            // 令牌要有的范围
	paged bool                                                                         // 是否能翻页
	read  func(context.Context, *ent.Client, agentaccess.Grant) (any, *listing, error) // 取数，列表和单项只给一种
}

// handler 四个接口共用同一段流程。
type handler struct {
	session agentaccess.Session // 核对令牌并打开只读快照
	routes  map[string]route    // 完整地址对应的接口
}

// answer 一次读取的完整内容，核对全部通过以后才输出。
type answer struct {
	data any              // 内容
	meta agentaccess.Meta // 附带说明
}

// New 合成一个处理程序，按完整地址匹配。
func New(session agentaccess.Session, desk Desk) http.Handler {
	return &handler{session: session, routes: map[string]route{
		"/agent/v1/me":        {label: "本人资料", need: agentaccess.ProfileSelf, read: readMe},
		"/agent/v1/todos":     {label: "待办", need: agentaccess.TodoSelf, paged: true, read: desk.read},
		"/agent/v1/org-units": {label: "组织", need: agentaccess.OrgRead, paged: true, read: readOrgs},
		"/agent/v1/positions": {label: "岗位", need: agentaccess.PositionRead, paged: true, read: readPositions},
	}}
}

// ServeHTTP 先核令牌和范围，再核参数，最后查库。途中被撤销时，已取到的内容不输出。
func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	id := agentaccess.RequestID(r.Context())
	at, ok := h.routes[r.URL.Path]
	if !ok || r.Method != http.MethodGet {
		agentaccess.Fail(w, agentaccess.ErrPath, id)
		return
	}
	// 数据时间取读取开始的时刻，不晚于快照。
	var out answer
	started := time.Now()
	err := h.session.Read(r, at.need, func(ctx context.Context, db *ent.Client, g agentaccess.Grant) error {
		var err error
		out, err = at.answer(r.WithContext(viewer.NewSystemViewerContext(ctx)), db, g)
		return at.fault(err, id)
	})
	if err != nil {
		agentaccess.Fail(w, at.fault(err, id), id)
		return
	}
	out.meta.RequestID, out.meta.AsOf = id, started.Format(time.RFC3339)
	agentaccess.Succeed(w, "ok", out.data, out.meta)
}

// answer 参数不对时不查库。列表只转换当前这一页。
func (at route) answer(r *http.Request, db *ent.Client, g agentaccess.Grant) (answer, error) {
	p, err := parsePage(r, at.paged)
	if err != nil {
		return answer{}, err
	}
	data, rows, err := at.read(r.Context(), db, g)
	if err != nil {
		return answer{}, err
	}
	if rows == nil {
		return answer{data: data}, nil
	}
	return p.cut(rows), nil
}

// fault 内部错误换成固定说明。不认识的只记请求编号、接口名和错误类型，不记原文。
func (at route) fault(err error, id string) error {
	var known *agentaccess.Fault
	switch {
	case err == nil:
		return nil
	case errors.As(err, &known):
		return known
	case errors.Is(err, identity.ErrUnauthenticated):
		return agentaccess.ErrToken
	case errors.Is(err, directory.ErrForbidden), errors.Is(err, roles.ErrForbidden), errors.Is(err, identity.ErrBookForbidden):
		return agentaccess.ErrScope
	// 账套、权限或组织版本在途中变了，重新查询即可。
	case errors.Is(err, directory.ErrConflict), errors.Is(err, roles.ErrConflict), errors.Is(err, directory.ErrPageChanged):
		return agentaccess.ErrChanged
	case errors.Is(err, directory.ErrNotFound):
		return agentaccess.ErrPath
	}
	log.Printf("AGENT_READ_FAILED 【AI只读-%s】请求=%q 错误类型=%T", at.label, id, err)
	return agentaccess.ErrInternal
}
