// 切换合同的基线清单：人工逐项登记 HcmPlatform 的 21 项操作及其去向。
package legacycontract

// 承接方式的三种取值，描述旧入口在整合实例上的现状。
const (
	// retained 保留：旧入口继续办理这一项操作。
	retained = "保留"
	// moved 迁移：旧入口不再办理，只回查原受理记录或返回已迁移，由承接 RPC 办理。
	moved = "迁移"
	// split 部分迁移：旧入口只有部分动作停办，其余动作仍在原入口办理。
	split = "部分迁移"
)

// 旧入口所在的服务，以及按 server 与 service 现状单独确认的保留项。
const (
	legacyService = "HcmPlatform" // 旧入口所在的服务，迁移和部分迁移不得指向它。
	myScopes      = "MyScopes"    // 本人范围回读。
)

// takeoverModes 是承接方式的全部取值。
var takeoverModes = []string{retained, moved, split}

// sessionNavigation 是保留统一会话与导航的 6 项操作。
var sessionNavigation = []string{"Login", "Refresh", "Logout", "Me", "Permissions", "Menu"}

// operation 是旧入口的一项操作及其去向。
type operation struct {
	name   string // 操作名，与 i_hcm.proto 的 rpc 名一致。
	method string // HTTP 方法。
	path   string // HTTP 路径模板。
	mode   string // 承接方式，取值为保留、迁移或部分迁移。
	target string // 承接 RPC，形如"服务.方法"；为空表示没有另外的承接入口。
	note   string // 补充说明；部分迁移时写明已停办的动作。
}

// successor 是承接 RPC 的 HTTP 契约。
type successor struct {
	method string // HTTP 方法。
	path   string // HTTP 路径模板。
}

// platformBaseline 逐项登记 HcmPlatform 的 21 项操作，顺序与 i_hcm.proto 的 rpc 声明一致。
// 操作名、方法和路径取自 api/protos/admin/service/v1/i_hcm.proto；去向取自 plans/205963 第 4 节、
// internal/server/http.go 和 internal/service 的现状。全部人工登记，不从运行中的服务反推。
var platformBaseline = []operation{
	// 会话与导航 6 项：保留统一入口，没有承接 RPC。
	{name: "Login", method: "POST", path: "/admin/v1/login", mode: retained},
	{name: "Refresh", method: "POST", path: "/admin/v1/refresh-token", mode: retained},
	{name: "Logout", method: "POST", path: "/admin/v1/logout", mode: retained},
	{name: "Me", method: "GET", path: "/admin/v1/me", mode: retained},
	{name: "Permissions", method: "GET", path: "/admin/v1/perm-codes", mode: retained},
	{name: "Menu", method: "GET", path: "/admin/v1/routes", mode: retained},
	// 角色 3 项：目录由两代入口共用同一份列表；预览和变更在整合实例上已停办，改由企业角色入口办理。
	{name: "ListRoles", method: "GET", path: "/admin/v1/hcm/roles", mode: retained, target: "EnterpriseRoles.ListDefinitions",
		note: "原入口与企业角色入口共用 definitionList，两代列表返回同一份企业版本"},
	{name: "PreviewRole", method: "POST", path: "/admin/v1/hcm/roles/preview", mode: moved, target: "EnterpriseRoles.PreviewDefinition",
		note: "整合实例上原入口直接返回已迁移"},
	{name: "ChangeRole", method: "POST", path: "/admin/v1/hcm/roles/change", mode: moved, target: "EnterpriseRoles.ApplyDefinition",
		note: "整合实例上原入口只回查原受理记录"},
	// 账号 5 项：三个只读查询仍由原入口提供；开户改在用户编辑办理，身份和停启用仍在原入口。
	{name: "ListAccounts", method: "GET", path: "/admin/v1/hcm/accounts", mode: retained},
	{name: "GetAccount", method: "GET", path: "/admin/v1/hcm/accounts/{id}", mode: retained},
	{name: "ListAccountPeople", method: "GET", path: "/admin/v1/hcm/account-people", mode: retained},
	{name: "PreviewAccount", method: "POST", path: "/admin/v1/hcm/accounts/preview", mode: split, target: "EnterpriseUsers.PreviewEditor",
		note: "仅开户停办，身份和停启用仍在原入口"},
	{name: "ChangeAccount", method: "POST", path: "/admin/v1/hcm/accounts/change", mode: split, target: "EnterpriseUsers.ApplyEditor",
		note: "仅开户停办，原入口只回查原受理记录"},
	// 分配 3 项：只读查询仍由原入口提供；角色上限改由企业角色模板整批办理，成员范围仍在原入口。
	{name: "GetAllocation", method: "GET", path: "/admin/v1/hcm/allocations", mode: retained},
	{name: "PreviewAllocation", method: "POST", path: "/admin/v1/hcm/allocations/preview", mode: split, target: "EnterpriseRoles.PreviewTemplate",
		note: "仅角色上限停办，成员范围仍在原入口"},
	{name: "ChangeAllocation", method: "POST", path: "/admin/v1/hcm/allocations/change", mode: split, target: "EnterpriseRoles.ApplyTemplate",
		note: "仅角色上限停办"},
	// 管理员 3 项：原入口继续办理，用户编辑经同一 adminchange 服务办理增设、交接与恢复。
	{name: "GetAdminStatus", method: "GET", path: "/admin/v1/hcm/administrators", mode: retained},
	{name: "PreviewAdmin", method: "POST", path: "/admin/v1/hcm/administrators/preview", mode: retained, target: "EnterpriseUsers.PreviewEditor",
		note: "原入口继续办理，用户编辑经同一 adminchange 服务办理"},
	{name: "ChangeAdmin", method: "POST", path: "/admin/v1/hcm/administrators/change", mode: retained, target: "EnterpriseUsers.ApplyEditor",
		note: "原入口继续办理，用户编辑经同一 adminchange 服务办理"},
	// 本人范围 1 项：server 无条件注册 HcmPlatform，service 仍按当前选择回读，依现状保留。
	{name: "MyScopes", method: "GET", path: "/admin/v1/hcm/my-scopes", mode: retained},
}

// successors 登记承接 RPC 的 HTTP 方法和路径，取自各自的 proto 定义，用来核对生成描述符里的目标确实存在。
var successors = map[string]successor{
	"EnterpriseRoles.ListDefinitions":   {method: "GET", path: "/admin/v1/enterprise-roles"},
	"EnterpriseRoles.PreviewDefinition": {method: "POST", path: "/admin/v1/enterprise-roles/preview"},
	"EnterpriseRoles.ApplyDefinition":   {method: "POST", path: "/admin/v1/enterprise-roles/apply"},
	"EnterpriseRoles.PreviewTemplate":   {method: "POST", path: "/admin/v1/enterprise-roles/template/preview"},
	"EnterpriseRoles.ApplyTemplate":     {method: "POST", path: "/admin/v1/enterprise-roles/template/apply"},
	"EnterpriseUsers.PreviewEditor":     {method: "POST", path: "/admin/v1/enterprise-users/editor/preview"},
	"EnterpriseUsers.ApplyEditor":       {method: "POST", path: "/admin/v1/enterprise-users/editor/apply"},
}
