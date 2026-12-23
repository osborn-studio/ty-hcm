// HTTP 注册核对：用真实路由器和生成的注册函数，把每条实际绑定经路由器分发一次，由桩记录命中的 RPC。
package server_test

import (
	// 标准库负责构造进程内请求并记录响应。
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	// Kratos 提供真实路由器，生成的管理端包提供与服务入口同款的注册函数。
	khttp "github.com/go-kratos/kratos/v2/transport/http"
	admin "go-wind-admin/api/gen/go/admin/service/v1"
)

// perRoutesRegister 返回路由器中实际注册的每条 EnterprisePersonnel 绑定对应的契约行。
func perRoutesRegister(t *testing.T) []perRouteRow {
	t.Helper()
	s, stub := perRoutesServe()
	var rows []perRouteRow
	// 枚举路由器里实际注册的每条绑定，逐条经路由器分发给生成的处理器。
	err := s.WalkRoute(func(r khttp.RouteInfo) error {
		rows = append(rows, perRoutesDispatch(t, s, stub, r))
		return nil
	})
	ensure(t, err)
	return rows
}

// perRoutesServe 建立只注册了 EnterprisePersonnel 的路由器：不监听端口，也不连接任何外部服务。
func perRoutesServe() (*khttp.Server, *perRoutesStub) {
	stub := &perRoutesStub{}
	s := khttp.NewServer()
	// 复用服务入口同款的生成注册函数，绑定结果与真实服务一致。
	admin.RegisterEnterprisePersonnelHTTPServer(s, stub)
	return s, stub
}

// perRoutesDispatch 经路由器向一条绑定发出请求，返回带 RPC 名及两端消息类型的契约行。
func perRoutesDispatch(t *testing.T, s *khttp.Server, stub *perRoutesStub, r khttp.RouteInfo) perRouteRow {
	t.Helper()
	stub.rpc, stub.in, stub.out = "", "", ""
	out := httptest.NewRecorder()
	// 在进程内直接分发，不经过网络。
	s.Handler.ServeHTTP(out, perRoutesRequest(r))
	// 生成的处理器固定返回 200，其他状态说明该绑定没有到达人员服务。
	if out.Code != http.StatusOK {
		t.Errorf("HTTP注册 %s %s 经路由器分发得到状态 %d", r.Method, r.Path, out.Code)
	}
	return perRouteRow{r.Method, r.Path, stub.rpc, stub.in, stub.out}
}

// perRoutesRequest 按绑定构造进程内请求：POST 携带空对象正文，GET 不带正文，与生成的绑定方式一致。
func perRoutesRequest(r khttp.RouteInfo) *http.Request {
	var body io.Reader
	// 只有 POST 声明了整单正文。
	if r.Method == http.MethodPost {
		body = strings.NewReader("{}")
	}
	req := httptest.NewRequest(r.Method, r.Path, body)
	req.Header.Set("Content-Type", "application/json")
	return req
}
