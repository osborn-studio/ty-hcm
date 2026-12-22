// 企业管理视图和本人授权访问严格隔离。
package server_test

import "testing"

const accessRoot = "enterprise-access/"

// TestDirectRoutes 未登录的真实访问、模拟和办理均不得读取任何数据。
func TestDirectRoutes(t *testing.T) {
	f := bookFixture(t)
	for _, path := range []string{"mine", "panel?userId=1"} {
		f.call(t, accessRoot+path, nil, 401)
	}
	for _, path := range []string{"apply", "preview", "simulate", "use"} {
		f.call(t, accessRoot+path, object{}, 401)
	}
}
