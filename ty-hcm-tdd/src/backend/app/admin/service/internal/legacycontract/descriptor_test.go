// 反射辅助：只读本仓库生成的 Protobuf 描述符和 google.api.http 注解，不接触运行中的服务。
package legacycontract

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"google.golang.org/genproto/googleapis/api/annotations"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	adminv1 "go-wind-admin/api/gen/go/admin/service/v1"
)

// legacyFile 是旧入口契约所在的 proto 文件。
const legacyFile = "admin/service/v1/i_hcm.proto"

// binding 是一次 HTTP 调用的方法与路径模板。
type binding struct {
	method string // HTTP 方法，如 GET、POST。
	path   string // 路径模板，路径参数仍写成花括号。
}

// files 是旧入口和两个承接服务所在的生成文件，直接引用生成的 Go protobuf 文件描述符。
var files = map[string]protoreflect.FileDescriptor{
	legacyService:     adminv1.File_admin_service_v1_i_hcm_proto,
	"EnterpriseRoles": adminv1.File_admin_service_v1_i_enterprise_roles_proto,
	"EnterpriseUsers": adminv1.File_admin_service_v1_i_enterprise_users_proto,
}

// platformOperations 遍历生成的 HcmPlatform 描述符，读出每项 RPC 的 google.api.http 注解，顺序与 rpc 声明一致。
func platformOperations(t *testing.T) []operation {
	t.Helper()
	// 先确认拿到的正是 i_hcm.proto 的生成描述符，避免基线对到别的文件。
	file := adminv1.File_admin_service_v1_i_hcm_proto
	if file.Path() != legacyFile {
		t.Fatalf("生成的描述符是 %s，应为 %s", file.Path(), legacyFile)
	}
	var ops []operation
	// 逐个 RPC 读出全部 HTTP 绑定。
	methods := service(t, legacyService).Methods()
	for i := range methods.Len() {
		m := methods.Get(i)
		// 没有 HTTP 注解的 RPC 不会出现在结果里，由等价核对报出。
		for _, b := range httpBindings(m) {
			ops = append(ops, operation{name: string(m.Name()), method: b.method, path: b.path})
		}
	}
	return ops
}

// service 按服务名取生成的服务描述符，找不到时直接终止本次测试。
func service(t *testing.T, name string) protoreflect.ServiceDescriptor {
	t.Helper()
	file, ok := files[name]
	// 只有登记过的服务文件才会被读取。
	if !ok {
		t.Fatalf("没有登记 %s 的生成描述符", name)
	}
	svc := file.Services().ByName(protoreflect.Name(name))
	// 文件里没有声明这个服务，同样视为登记错误。
	if svc == nil {
		t.Fatalf("%s 里没有 %s 服务", file.Path(), name)
	}
	return svc
}

// httpBindings 读出 RPC 上的 google.api.http 注解，主规则与附加绑定各算一条。
func httpBindings(m protoreflect.MethodDescriptor) []binding {
	opts := m.Options()
	// 没有选项自然没有 HTTP 注解。
	if opts == nil {
		return nil
	}
	rule, _ := proto.GetExtension(opts, annotations.E_Http).(*annotations.HttpRule)
	// 注解缺失或类型不符时不返回绑定。
	if rule == nil {
		return nil
	}
	// 附加绑定与主规则同样有效，逐条展开。
	out := []binding{pattern(rule)}
	for _, extra := range rule.GetAdditionalBindings() {
		out = append(out, pattern(extra))
	}
	return out
}

// pattern 把一条 HTTP 规则转换成方法和路径模板。
func pattern(rule *annotations.HttpRule) binding {
	// 规则里只会有一种路径写法。
	switch p := rule.GetPattern().(type) {
	case *annotations.HttpRule_Get:
		return binding{method: "GET", path: p.Get}
	case *annotations.HttpRule_Post:
		return binding{method: "POST", path: p.Post}
	case *annotations.HttpRule_Put:
		return binding{method: "PUT", path: p.Put}
	case *annotations.HttpRule_Patch:
		return binding{method: "PATCH", path: p.Patch}
	case *annotations.HttpRule_Delete:
		return binding{method: "DELETE", path: p.Delete}
	case *annotations.HttpRule_Custom:
		return binding{method: p.Custom.Kind, path: p.Custom.Path}
	}
	// 没有路径写法的规则不可能来自生成的描述符。
	return binding{}
}

// served 按"服务.方法"在生成的描述符里查找承接 RPC，返回它唯一的 HTTP 绑定。
func served(t *testing.T, target string) (binding, bool) {
	t.Helper()
	owner, method, ok := strings.Cut(target, ".")
	// 承接 RPC 必须写成"服务.方法"。
	if !ok {
		t.Fatalf("承接 RPC %q 应写成 服务.方法", target)
	}
	m := service(t, owner).Methods().ByName(protoreflect.Name(method))
	// 目标服务里没有这个方法，即目标不存在。
	if m == nil {
		return binding{}, false
	}
	bindings := httpBindings(m)
	// 一个目标 RPC 应当只有一条 HTTP 绑定。
	if len(bindings) != 1 {
		t.Fatalf("%s 有 %d 条 HTTP 绑定，应恰好 1 条", target, len(bindings))
	}
	return bindings[0], true
}

// checkTarget 核对一个承接 RPC：先在登记表里有方法和路径，再与生成描述符里的 HTTP 绑定逐字相同。
func checkTarget(t *testing.T, target string) {
	t.Helper()
	want, ok := successors[target]
	// 基线引用了没有登记的承接 RPC，等于没有可核对的方法和路径。
	if !ok {
		t.Errorf("承接 RPC %s 没有登记 HTTP 方法和路径", target)
		return
	}
	// 到生成的目标服务描述符里找这条 RPC 及其绑定。
	got, ok := served(t, target)
	if !ok {
		t.Errorf("生成的描述符里没有承接 RPC %s", target)
		return
	}
	// 方法和路径必须逐字一致。
	if got.method != want.method || got.path != want.path {
		t.Errorf("承接 RPC %s 应为 %s %s，生成的描述符为 %s %s", target, want.method, want.path, got.method, got.path)
	}
}

// takeoverProblems 返回一项管理动作的去向登记问题：方式不在三种之内、迁移却没有指向别的服务、部分迁移没有说明。
func takeoverProblems(op operation) []string {
	var problems []string
	// 承接方式只能是登记过的取值。
	if !slices.Contains(takeoverModes, op.mode) {
		problems = append(problems, "的承接方式"+op.mode+"不在登记范围")
	}
	// 迁移和部分迁移必须指向别的服务；保留时承接 RPC 可有可无，有则表示新旧入口共用同一服务。
	if op.mode != retained && (op.target == "" || strings.HasPrefix(op.target, legacyService+".")) {
		problems = append(problems, "登记为"+op.mode+"，却没有指向别的服务的承接 RPC")
	}
	// 部分迁移必须写明哪些动作已经停办。
	if op.mode == split && op.note == "" {
		problems = append(problems, "登记为部分迁移，却没有写明已停办的动作")
	}
	return problems
}

// managementActions 从操作清单里取出管理动作，即除去会话导航和 MyScopes 之外的全部操作。
func managementActions(ops []operation) []operation {
	var actions []operation
	// 保持原有顺序，逐项筛选。
	for _, op := range ops {
		if !slices.Contains(sessionNavigation, op.name) && op.name != myScopes {
			actions = append(actions, op)
		}
	}
	return actions
}

// named 按操作名在操作清单里查找一项。
func named(ops []operation, name string) (operation, bool) {
	for _, op := range ops {
		// 找到第一个同名项即返回，重复登记由专门的不重复核对报出。
		if op.name == name {
			return op, true
		}
	}
	return operation{}, false
}

// names 取出操作清单里的全部操作名，保持原有顺序。
func names(ops []operation) []string {
	var out []string
	// 逐项取出操作名。
	for _, op := range ops {
		out = append(out, op.name)
	}
	return out
}

// repeated 返回出现超过一次的名称，按字典序排列。
func repeated(list []string) []string {
	counts := map[string]int{}
	// 先统计每个名称出现的次数。
	for _, name := range list {
		counts[name]++
	}
	var dup []string
	// 只留下重复的，顺序稳定便于阅读。
	for _, name := range slices.Sorted(maps.Keys(counts)) {
		if counts[name] > 1 {
			dup = append(dup, name)
		}
	}
	return dup
}

// key 是核对和报错用的组合键，操作名、方法和路径任一不同都算不同的项。
func (op operation) key() string {
	return op.name + " " + op.method + " " + op.path
}

// tally 按"操作名 方法 路径"的组合键统计每项出现的次数。
func tally(ops []operation) map[string]int {
	counts := map[string]int{}
	// 逐项累加，重复登记会体现为大于 1 的计数。
	for _, op := range ops {
		counts[op.key()]++
	}
	return counts
}

// gaps 返回 side 一侧相对 other 的问题：side 里重复登记的项，以及 other 里缺少的项，按键排序。
func gaps(side, other map[string]int, sideName, otherName string) []string {
	var problems []string
	// 键先排序，报出的顺序稳定。
	for _, k := range slices.Sorted(maps.Keys(side)) {
		// 出现两次以上即重复。
		if side[k] > 1 {
			problems = append(problems, sideName+"重复："+k)
		}
		// 对方一次都没有即为单向缺少。
		if other[k] == 0 {
			problems = append(problems, otherName+"缺少："+k)
		}
	}
	return problems
}
