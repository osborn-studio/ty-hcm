// 版本只影响两个既有 GET 的应答格式，授权条件仍由服务端核实。
package service

import (
	"context"
	khttp "github.com/go-kratos/kratos/v2/transport/http"
	"net/http"
)

// personnelEntryV1 仅接受完整规范路径与唯一版本声明。
func personnelEntryV1(ctx context.Context) bool {
	return personnelVersion(ctx, "1")
}

// personnelVersion 缺省、重复或非规范路径均不升级。
func personnelVersion(ctx context.Context, version string) bool {
	r, ok := khttp.RequestFromServerContext(ctx)
	if !ok || r.Method != http.MethodGet || r.URL.RawQuery != "" {
		return false
	}
	// 只允许菜单和名册能力协商，禁止同前缀请求继承。
	switch r.URL.EscapedPath() {
	case "/admin/v1/routes", "/admin/v1/enterprise-personnel/capabilities":
		values := r.Header.Values("X-Hcm-Personnel-Entry")
		return len(values) == 1 && values[0] == version
	}
	return false
}
