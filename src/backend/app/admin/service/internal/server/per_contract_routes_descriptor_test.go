// Go 描述符核对：从编译进程序的管理端绑定描述符取出 EnterprisePersonnel 每个方法的 HTTP 规则与两端消息。
package server_test

import (
	"net/http"
	"testing"

	admin "go-wind-admin/api/gen/go/admin/service/v1"
	"google.golang.org/genproto/googleapis/api/annotations"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// perRoutesSourcePackage 是人员源消息所在的 Protobuf 包，管理端绑定只能引用它。
const perRoutesSourcePackage = "hcm.service.v1"

// perRoutesDescriptor 返回描述符中 EnterprisePersonnel 每个方法对应的契约行。
func perRoutesDescriptor(t *testing.T) []perRouteRow {
	t.Helper()
	file := admin.File_admin_service_v1_i_enterprise_personnel_proto
	// 绑定文件只应导出这一个服务，其他服务不得混入。
	svc := file.Services().ByName("EnterprisePersonnel")
	if svc == nil || file.Services().Len() != 1 {
		t.Fatalf("描述符中 EnterprisePersonnel 缺失，或绑定文件混入了其他服务")
	}
	methods := svc.Methods()
	rows := make([]perRouteRow, 0, methods.Len())
	// 逐个方法读取两端消息与 google.api.http 规则。
	for i := range methods.Len() {
		rows = append(rows, perRouteMethod(t, methods.Get(i)))
	}
	return rows
}

// perRouteMethod 把一个方法描述符整理成契约行，并要求两端消息都来自人员源包。
func perRouteMethod(t *testing.T, m protoreflect.MethodDescriptor) perRouteRow {
	t.Helper()
	// 两端消息必须来自源领域包，短名才有唯一含义。
	for _, msg := range []protoreflect.MessageDescriptor{m.Input(), m.Output()} {
		// 所属包取消息所在文件的完整包名。
		if string(msg.ParentFile().Package()) != perRoutesSourcePackage {
			t.Errorf("Go描述符 RPC %s 的消息 %s 不来自 %s", m.Name(), msg.FullName(), perRoutesSourcePackage)
		}
	}
	rule, _ := proto.GetExtension(m.Options(), annotations.E_Http).(*annotations.HttpRule)
	// 没有 HTTP 规则的方法没有对外入口，交给比对环节报告。
	if rule == nil {
		return perRouteRow{rpc: string(m.Name()), in: string(m.Input().Name()), out: string(m.Output().Name())}
	}
	method, path := perRouteRule(rule)
	return perRouteRow{method, path, string(m.Name()), string(m.Input().Name()), string(m.Output().Name())}
}

// perRouteRule 取出 HTTP 规则里唯一声明的协议方法与路径；人员入口只使用 POST 与 GET。
func perRouteRule(rule *annotations.HttpRule) (method, path string) {
	switch {
	// POST 整单提交正文。
	case rule.GetPost() != "":
		return http.MethodPost, rule.GetPost()
	// GET 不带正文。
	case rule.GetGet() != "":
		return http.MethodGet, rule.GetGet()
	}
	return "", ""
}
