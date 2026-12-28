// 人事能力预检只信任服务端核准的动作目录，补齐条件后交统一授权判定。
package per

import (
	"slices"
	"strings"

	"go-wind-admin/app/admin/service/internal/policy"
)

// personnelMenu 是人事模块在统一授权中的固定入口，不取自请求。
const personnelMenu = "personnel"

const (
	ConfigLoad    = "config_load"    // 准备规则，不能据此核对。
	ConfigConfirm = "config_confirm" // 独立核对本版规则，不能据此准备。
)

// personnelSpec 是服务端核准目录中一个人事动作必须满足的完整条件。
type personnelSpec struct {
	state  string            // 单据状态
	flow   string            // 流程操作，空值表示没有流程
	node   string            // 审批节点
	fields map[string]string // 字段及其用途
}

// catalogSpecs 是服务端目录中每个原子人事动作的固定条件，不在请求中扩展。
var catalogSpecs = map[string]personnelSpec{
	// 查重只显示掩码身份信息，不继承入职写权限。
	"match":   {state: "STATELESS", fields: map[string]string{"personNo": "masked", "name": "masked"}},
	"pending": {state: "STATELESS", fields: map[string]string{"personNo": "masked", "name": "masked"}},
	// 名册查看不涉及流程，只读工号并按掩码查看姓名。
	"roster": {state: "STATELESS", fields: map[string]string{"staffNo": "read", "name": "masked"}},
	// 材料写入与原件读取分别核准，不继承办理资格。
	"upload":   {state: "DRAFT", fields: map[string]string{"material": "write"}},
	"download": {state: "DRAFT", fields: map[string]string{"material": "original"}},
	// 入职提交在草稿上写入工号和姓名，属于 submit 节点的 submit 操作。
	"reschedule_exit":         {state: "DRAFT", flow: "submit", node: "submit", fields: map[string]string{"employmentNo": "read", "effectiveOn": "read", "term": "write"}},
	"cancel_exit":             {state: "DRAFT", flow: "submit", node: "submit", fields: map[string]string{"employmentNo": "read", "effectiveOn": "read", "term": "write"}},
	"restore_exit":            {state: "DRAFT", flow: "submit", node: "submit", fields: map[string]string{"employmentNo": "read", "effectiveOn": "read", "term": "write"}},
	"restore_exit_approve":    {state: "PENDING", flow: "approve", node: "approve", fields: map[string]string{"employmentNo": "read", "effectiveOn": "read", "term": "read"}},
	"verify_exit_replacement": {state: "READY", flow: "confirm", node: "execute", fields: map[string]string{"employmentNo": "read", "effectiveOn": "read", "term": "read"}},
	"exit_replace":            {state: "READY", flow: "confirm", node: "execute", fields: map[string]string{"employmentNo": "read", "effectiveOn": "read", "term": "read"}},
	"confirm_exit":            {state: "READY", flow: "confirm", node: "execute", fields: map[string]string{"employmentNo": "read", "effectiveOn": "read", "term": "read"}},
	"entry":                   {state: "DRAFT", flow: "submit", node: "submit", fields: map[string]string{"staffNo": "write", "name": "write"}},
	// 规则由有权准备人提交，待核版只能由另一位有确认资格的自然人核对。
	ConfigLoad:    {state: "STATELESS", fields: map[string]string{"config": "write"}},
	ConfigConfirm: {state: "REQUESTED", flow: "confirm", node: "config", fields: map[string]string{"config": "read"}},
	// 文件预检不能复用入职或原件下载资格。
	"enroll_submit":   {state: "STATELESS", fields: map[string]string{"file": "write", "salary": "read"}},
	"enroll_check":    {state: "STATELESS", fields: map[string]string{"file": "write", "salary": "read"}},
	"import":          {state: "STATELESS", fields: map[string]string{"file": "write"}},
	"import_download": {state: "STATELESS", fields: map[string]string{"file": "read"}},
	// 换卡提交写四项新卡资料，核对只读卡面并单列原照用途。
	"requestCard": {state: "ACTIVE", flow: "submit", node: "submit", fields: map[string]string{
		"bank.name": "write", "bank.number": "write", "bank.holder": "write", "bank.photo": "write"}},
	"checkCard": {state: "VERIFY", flow: "review", node: "card", fields: map[string]string{
		"name": "read", "bank.name": "read", "bank.number": "read", "bank.holder": "read", "bank.photo": "original"}},
	// 名册生成与工资签发是各自的文件写入资格，不继承查看或导入资格。
	"export":        {state: "STATELESS", fields: map[string]string{"file": "write"}},
	"payroll_issue": {state: "STATELESS", fields: map[string]string{"file": "write"}},
	// 两类文件的领取分别核准为文件读取资格，不继承生成或签发资格。
	"export_download":  {state: "STATELESS", fields: map[string]string{"file": "read"}},
	"payroll_download": {state: "STATELESS", fields: map[string]string{"file": "read"}},
}

// personnelCatalog 返回动作在服务端目录中的条件副本，未列入的动作没有可核验的条件。
func personnelCatalog(action string) (personnelSpec, bool) {
	spec, ok := catalogSpecs[action]
	if !ok {
		return personnelSpec{}, false
	}
	// 每次返回新的条件副本，调用方改写请求不会影响目录。
	if spec.fields != nil {
		fields := make(map[string]string, len(spec.fields))
		for key, use := range spec.fields {
			fields[key] = use
		}
		spec.fields = fields
	}
	return spec, true
}

// ConfigConfirmCapability 只投影单个门店的配置核对能力，不推定具体规则的准备人。
func ConfigConfirmCapability(q policy.Request, g policy.Grant) bool {
	if q.Action != ConfigConfirm || !independentPerson(q.Actor) || len(q.Objects) != 1 || blankKey(q.Objects[0]) {
		return false
	}
	// 提示和办理要求相同的核对流程、精确节点、待核状态及配置读取用途。
	spec, ok := personnelCatalog(q.Action)
	return ok && g.Node == spec.node && g.CoversCapability(catalogRequest(q, spec))
}

// Allows 用服务端目录覆盖人事动作条件后交统一决策，未知动作、办理人或对象缺失、只有空白时拒绝。
func Allows(q policy.Request, grants []policy.Grant) bool {
	spec, known := personnelCatalog(q.Action)
	// 目录之外没有可核验的条件；可信上下文的自然人键或对象缺失、只有空白时同样无法判定。
	if !known || blankKey(q.Actor) || len(q.Objects) == 0 || slices.ContainsFunc(q.Objects, blankKey) {
		return false
	}
	// 配置命令传锁内归并后的自然人键。确认时检查准备人，独立性由统一流程判定核验。
	if (q.Action == ConfigLoad || q.Action == ConfigConfirm) && !independentPerson(q.Actor) {
		return false
	}
	if q.Action == ConfigConfirm && !independentPerson(q.Maker) {
		return false
	}
	return policy.Decide(catalogRequest(q, spec), exactNodeGrants(grants, spec.node)).Allowed
}

// exactNodeGrants 对有流程的动作去掉未明确指定节点的批准授权，缺失节点不能作为通配符放行。
func exactNodeGrants(grants []policy.Grant, node string) []policy.Grant {
	// 没有流程的动作不限定节点，授权原样参与判定。
	if node == "" {
		return grants
	}
	kept := make([]policy.Grant, 0, len(grants))
	for _, g := range grants {
		// 拒绝授权保持原样，缺失节点不能令适用拒绝失效。
		if g.Deny || g.Node == node {
			kept = append(kept, g)
		}
	}
	return kept
}

// blankKey 判断自然人键或对象键是否为空或只有空白，空白键等同于缺失。
func blankKey(key string) bool {
	return strings.TrimSpace(key) == ""
}

// catalogRequest 保留可信上下文，菜单、字段、状态和流程一律换成目录给定值。
func catalogRequest(q policy.Request, spec personnelSpec) policy.Request {
	q.Menu, q.State, q.Flow, q.Node, q.Fields = personnelMenu, spec.state, spec.flow, spec.node, spec.fields
	return q
}

// RosterReadFields 筛出名册列和店长可配置的资料用途，实际可读范围还要与有效矩阵求交。
// 旧人员备注尚未证明工作归属，不能转授给新动作。原单、卡尾和内部键也不继承。
func RosterReadFields(action, state string, approved map[string][]string) map[string][]string {
	step := fieldSteps[action]
	if action != "handle" && action != "storeView" || !slices.Contains(step.states, state) {
		return nil
	}
	allowed := map[string][]string{}
	// 原件仅保留明确授权的原件用途，普通名册列不能带入额外用途。
	columns := []string{"staffNo", "name", "status", "company", "store", "department", "position", "relation", "payGroup"}
	for key, uses := range approved {
		optional := step.duty == managing && optionalStoreView(key)
		if !optional && !slices.Contains(columns, key) {
			continue
		}
		if use := fieldUse(key); step.duty.readable(key) && slices.Contains(uses, use) {
			allowed[key] = []string{use}
		}
	}
	return allowed
}
