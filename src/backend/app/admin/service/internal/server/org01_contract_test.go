// 编译后的服务描述符与实际 ProtoJSON 同步核验。
package server_test

import (
	"encoding/json"
	admin "go-wind-admin/api/gen/go/admin/service/v1"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"google.golang.org/genproto/googleapis/api/annotations"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"strings"
	"testing"
)

// TestORG01ContractFields 原分配界面和成员影响只增加响应字段。
func TestORG01ContractFields(t *testing.T) {
	verifyContractField(t, &api.PersonalScopes{}, 3, "context")
	verifyContractField(t, &api.AllocationView{}, 10, "context")
	verifyContractField(t, &api.UserEditor{}, 8, "context")
	verifyContractField(t, &api.AllocationImpact{}, 11, "review")
}

// verifyContractField 确认新字段未占用旧字段编号。
func verifyContractField(t *testing.T, v proto.Message, n protoreflect.FieldNumber, name string) {
	t.Helper()
	f := v.ProtoReflect().Descriptor().Fields().ByNumber(n)
	if f == nil || f.JSONName() != name || f.Kind() != protoreflect.MessageKind || f.IsList() {
		t.Fatal("响应字段漂移", name)
	}
}

// TestORG01ContractLines 行标识与时间逐号检查类型。
func TestORG01ContractLines(t *testing.T) {
	names := "itemId itemName objectId objectName group from until dateFrom dateTo immediate"
	checkContractShape(t, &api.MemberScopeLine{}, names, "string string string string string string string string string bool")
	checkContractShape(t, &api.ScopeContext{}, "bookId timeZone evaluatedAt", "string string string")
	names = "context roleId action sourceVersion beforeRows afterRows beforeCount afterCount"
	checkContractShape(t, &api.MemberScopeReview{}, names, "message uint32 string string message message uint32 uint32")
	fields := (&api.PersonalScope{}).ProtoReflect().Descriptor().Fields()
	for n, k := range []string{"dateFrom", "dateTo"} {
		f := fields.ByNumber(protoreflect.FieldNumber(n + 11))
		if f == nil || f.JSONName() != k || f.Kind() != protoreflect.StringKind {
			t.Fatal("个人业务日期漂移")
		}
	}
}

// checkContractShape 只允许两侧条件为列表。
func checkContractShape(t *testing.T, v proto.Message, names, kinds string) {
	fs := v.ProtoReflect().Descriptor().Fields()
	if fs.Len() != len(strings.Fields(names)) {
		t.Fatal("字段数变化")
	}
	for n, name := range strings.Fields(names) {
		f := fs.ByNumber(protoreflect.FieldNumber(n + 1))
		many := name == "beforeRows" || name == "afterRows"
		if f == nil || f.JSONName() != name || f.Kind().String() != strings.Fields(kinds)[n] || f.IsList() != many {
			t.Fatal("字段变化", name)
		}
	}
}

// TestORG01ContractJSON 七口共用 ProtoJSON，分别保留空消息与消息缺省的差异。
func TestORG01ContractJSON(t *testing.T) {
	in := &api.AllocationImpact{GuardVersion: 9007199254740993, Review: &api.MemberScopeReview{Context: &api.ScopeContext{BookId: "9007199254740993", TimeZone: "Asia/Shanghai"}}}
	raw, err := protojson.Marshal(in)
	ensure(t, err)
	var v object
	ensure(t, json.Unmarshal(raw, &v))
	r := v["review"].(object)
	if v["guardVersion"] != "9007199254740993" || r["beforeCount"] != nil || r["beforeRows"] != nil || r["context"].(object)["bookId"] != v["guardVersion"] {
		t.Fatal("空值或大整数有损")
	}
	var out api.AllocationImpact
	ensure(t, protojson.Unmarshal(raw, &out))
	if !proto.Equal(in, &out) {
		t.Fatal("往返失真")
	}
	// 原编辑申请不能回传展示核对字段。
	if protojson.Unmarshal([]byte(`{"review":{}}`), &api.UserEdit{}) == nil {
		t.Fatal("原申请接受展示字段")
	}
}

// TestORG01ContractRoutes 管理 BFF 的方法、路径与请求体逐一断言。
func TestORG01ContractRoutes(t *testing.T) {
	h := admin.File_admin_service_v1_i_hcm_proto.Services().ByName("HcmPlatform")
	u := admin.File_admin_service_v1_i_enterprise_users_proto.Services().ByName("EnterpriseUsers")
	checkContractRoute(t, h, "MyScopes", "hcm/my-scopes")
	checkContractRoute(t, h, "GetAllocation", "hcm/allocations")
	checkContractRoute(t, h, "PreviewAllocation", "hcm/allocations/preview")
	checkContractRoute(t, h, "ChangeAllocation", "hcm/allocations/change")
	checkContractRoute(t, u, "ReadEditor", "enterprise-users/editor")
	checkContractRoute(t, u, "PreviewEditor", "enterprise-users/editor/preview")
	checkContractRoute(t, u, "ApplyEditor", "enterprise-users/editor/apply")
}

// checkContractRoute 三个不传正文的查询，其他均提交原整单。
func checkContractRoute(t *testing.T, svc protoreflect.ServiceDescriptor, name protoreflect.Name, path string) {
	t.Helper()
	rule := proto.GetExtension(svc.Methods().ByName(name).Options(), annotations.E_Http).(*annotations.HttpRule)
	want := "/admin/v1/" + path
	if strings.HasSuffix(path, "preview") || strings.HasSuffix(path, "apply") || strings.HasSuffix(path, "change") {
		if rule.GetPost() != want || rule.Body != "*" {
			t.Fatal("写入口漂移", path)
		}
		return
	}
	if rule.GetGet() != want || rule.Body != "" {
		t.Fatal("查询入口漂移", path)
	}
}
