// 人事资料按单笔动作核权。调用方按当前单据和生效授权提供事实，不传入角色名。
package per

import (
	"encoding/json"
	"slices"
	"strings"

	"go-wind-admin/app/admin/service/internal/policy"
)

// FieldAccess 只描述一名当事人的一笔动作，主体和资料归属由服务端核实。
type FieldAccess struct {
	Subject    string         // 与办理人同口径、已归并别名的当事人自然人键
	UpdateMask []string       // 逐叶字段路径，点分层级，不接受父项代替
	Data       map[string]any // 保留显式空值的实际更新对象，解码前须排除重复键
	Fillable   []string       // 本步骤准填或指定补交项，已扣除跨公司只读项
	Sources    []string       // 服务端逐项识别的全部所属资料或核对依据，分类不全不得传入部分清单
	Verified   bool           // 服务端已核实，可单独给出无明细的已核验结论
}

// fieldDuty 表示一项当前职责，不将兼任人的多份分配合成一个角色。
type fieldDuty uint8

const (
	handling     fieldDuty = 1 << iota // 经办
	approving                          // 审批
	managing                           // 本店负责人
	arriving                           // 本单到岗确认
	personal                           // 本人
	receiving                          // 接收店确认
	matchingName                       // 同名核对
	checkingCard                       // 新卡核对
)

// 相同的资料范围只定义一次，各列仍需独立授权。
const (
	caseView     = handling | approving                          // 经办和审批资料
	storeViewers = caseView | managing                           // 含本店负责人的工作资料
	commonView   = storeViewers | arriving | personal            // 五列共有
	identityView = caseView | arriving | personal | matchingName // 查验和同名核对
	cardView     = handling | personal | checkingCard            // 工资卡核对
	formView     = caseView | personal                           // 登记表及材料
)

// fieldStep 固定原子动作的职责、步骤和必看项，节点编号取自服务端当前流程。
type fieldStep struct {
	duty     fieldDuty // 本次只取一个职责
	edit     bool      // 是否为写入动作
	flow     string    // 适用的流程操作，无流程时为空
	states   []string  // 本动作适用的业务阶段
	required []string  // 即使未请求返回也必须具有查看权的资料
}

// fieldSteps 以内部业务阶段限定适用范围，具体对象及期间还要通过统一授权。
var fieldSteps = map[string]fieldStep{
	// 逐字段投影，办完查验或进入改期后到岗资格不再适用。
	"handle":       {duty: handling, states: []string{"FILL", "SUPPLEMENT", "VERIFY", "RETURNED", "APPROVING", "ARRIVAL", "COMPLETED", "ACTIVE", "EXIT"}},
	"approvalView": {duty: approving, states: []string{"APPROVING", "APPROVED", "ARRIVAL", "COMPLETED"}},
	"storeView":    {duty: managing, states: []string{"ARRIVAL", "ACTIVE", "EXIT", "COMPLETED"}},
	"arrivalView":  {duty: arriving, states: []string{"ARRIVAL"}},
	"selfView":     {duty: personal, states: []string{"FILL", "SUPPLEMENT", "VERIFY", "APPROVING", "ARRIVAL", "COMPLETED"}},
	// 接收、审批与原件核对分别要求本步骤的完整依据。
	"receive":   {duty: receiving, flow: "confirm", states: []string{"APPROVING"}, required: []string{"name", "staffNo", "date", "position"}},
	"approve":   {duty: approving, flow: "approve", states: []string{"APPROVING"}, required: []string{"name", "identity.number", "identity.photo", "salary"}},
	"checkName": {duty: matchingName, flow: "review", states: []string{"VERIFY"}, required: []string{"name", "identity.number", "identity.photo"}},
	"checkCard": {duty: checkingCard, flow: "review", states: []string{"VERIFY"}, required: []string{"name", "bank.name", "bank.number", "bank.holder", "bank.photo"}},
	// 到岗提交可由有资格的原经办办理，不能借此改原文。
	"inspect":  {duty: arriving, states: []string{"ARRIVAL"}, required: arrivalEvidence},
	"arrival":  {duty: arriving, edit: true, flow: "submit", states: []string{"ARRIVAL"}, required: arrivalEvidence},
	"inPerson": {duty: handling, edit: true, states: []string{"ARRIVAL"}},
	// 本人填写、本人确认、代录、核验和安排分别授权。
	"selfFill":    {duty: personal, edit: true, states: []string{"FILL", "SUPPLEMENT"}},
	"selfConfirm": {duty: personal, edit: true, states: []string{"VERIFY", "APPROVING", "ARRIVAL"}},
	"proxyFill":   {duty: handling, edit: true, states: []string{"FILL", "SUPPLEMENT", "VERIFY", "RETURNED"}},
	"verify":      {duty: handling, edit: true, states: []string{"VERIFY"}},
	"arrange":     {duty: handling, edit: true, states: []string{"FILL", "VERIFY", "RETURNED"}},
	// 在职直改电话与改名申请不共用动作，备注只可单独改。
	"changePhone":     {duty: handling, edit: true, states: []string{"ACTIVE"}},
	"requestName":     {duty: handling, edit: true, flow: "submit", states: []string{"ACTIVE"}},
	"requestIdentity": {duty: handling, edit: true, flow: "submit", states: []string{"ACTIVE"}},
	"requestCard":     {duty: handling, edit: true, flow: "submit", states: []string{"ACTIVE"}},
	"note":            {duty: handling, edit: true, states: []string{"ACTIVE"}},
	"exit":            {duty: handling, edit: true, states: []string{"EXIT"}},
}

// arrivalEvidence 是亲验和确认到岗都必须核对的身份及任职依据。
var arrivalEvidence = []string{"name", "phone", "identity.kind", "identity.number", "identity.photo", "store", "position", "date", "relation", "confirmation"}

// ArrivalFields 让待办候选、现场查验和提交执行共用资料矩阵下限。
func ArrivalFields() []string {
	return slices.Clone(arrivalEvidence)
}

// fieldLimit 表示初始矩阵中一个叶子项的可见职责和常规修改动作。
type fieldLimit struct {
	viewers fieldDuty // 可见该项的职责集合
	edit    string    // 经授权步骤可用的修改动作，空值只读
}

// fieldLimits 拆分组合行，父对象、未知类别及未列出的用途均不授权。
var fieldLimits = map[string]fieldLimit{
	// 本人及代录项，证件和银行卡的原件独立核权。
	"name":            {commonView | receiving | matchingName | checkingCard, "proxyFill"},
	"phone":           {commonView, "proxyFill"},
	"identity.kind":   {identityView, "proxyFill"},
	"identity.number": {identityView, "proxyFill"},
	"identity.photo":  {identityView, "proxyFill"},
	"bank.name":       {cardView, "proxyFill"},
	"bank.number":     {cardView, "proxyFill"},
	"bank.holder":     {cardView, "proxyFill"},
	"bank.photo":      {cardView, "proxyFill"},
	"registration":    {formView, "proxyFill"},
	"materials":       {formView, "proxyFill"},
	// 任职安排，接收职责只增日期和岗位。
	"company":    {commonView, "arrange"},
	"department": {commonView, "arrange"},
	"store":      {commonView, "arrange"},
	"position":   {commonView | receiving, "arrange"},
	"date":       {commonView | receiving, "arrange"},
	"supervisor": {commonView, "arrange"},
	"relation":   {commonView, "arrange"},
	// 结果、工资和编制分别核定，余额永不接受写入。
	"staffNo":          {storeViewers | receiving, ""},
	"status":           {storeViewers, ""},
	"history.position": {storeViewers, ""},
	"history.salary":   {caseView, ""},
	"entryResult":      {personal, ""},
	"salary":           {formView, "arrange"},
	"payGroup":         {caseView, "arrange"},
	"balance":          {storeViewers, ""},
	"exemptReason":     {storeViewers, "arrange"},
	// 结论、本人填写提示和后台明细不能互相代替。
	"proxyReason":        {caseView, "proxyFill"},
	"confirmation":       {caseView | arriving | personal, "inPerson"},
	"confirmationDetail": {caseView, ""},
	"verification":       {storeViewers | arriving, "verify"},
	"verified":           {storeViewers | arriving, ""},
	"fillHint":           {personal, ""},
	"opinion":            {caseView, ""},
	// 只有到岗确认人可填写实际结果，店长默认不见离职原因。
	"arrivalDate":     {storeViewers | arriving, "arrival"},
	"absenceReason":   {storeViewers | arriving, "arrival"},
	"exitReason":      {caseView, "exit"},
	"exitExplanation": {caseView, "exit"},
	"handover":        {storeViewers, "exit"},
	"changeProof":     {caseView, "requestName"},
	"note":            {handling, "note"},
}

// Allows 只返回整笔判定。投影按项调用，复合原件或一次写入必须整体调用。
// 请求提供可信的当前动作、阶段和节点，读取用 Fields 指定用途，写入只取掩码与实际内容。
func (a FieldAccess) Allows(q policy.Request, grants []policy.Grant) bool {
	return a.allows(q, grants, nil)
}

// allows 对同一份资料集合同时核职责、有效版和整份平台授权。未指定版本时只保留默认可见项。
func (a FieldAccess) allows(q policy.Request, grants []policy.Grant, m FieldMatrix) bool {
	step, known := fieldSteps[q.Action]
	// 先确定业务资格，不允许借其它职责办理本人单据。
	if !known || !step.applies(q, a.Subject) {
		return false
	}
	// 从实际数据提取完整写入集合，不能仅信任声明的字段。
	fields := q.Fields
	if step.edit {
		fields = a.changes()
	}
	// 覆盖请求、硬性必看项和混合内容的全部来源。
	reads := a.reads(q, step, fields)
	if !step.covers(m, q.Action, reads, fields) {
		return false
	}
	// 复用既有人事目录固定菜单和条件。
	spec := personnelSpec{state: q.State, flow: step.flow, node: q.Node, fields: reads}
	return step.authorize(q, spec, fields, grants)
}

// AllowsRead 只按读取语义检查字段，不借用写入动作，供只读查询逐项核权。
func (a FieldAccess) AllowsRead(q policy.Request, fields map[string]string, grants []policy.Grant) bool {
	step, known := fieldSteps[q.Action]
	// 未知动作或身份不符时不得读取任何字段。
	if !known || !step.applies(q, a.Subject) {
		return false
	}
	// 只读投影不改变字段用途，按读取集合复用统一判定。
	step.edit = false
	reads := a.reads(q, step, fields)
	if len(reads) == 0 {
		return false
	}
	spec := personnelSpec{state: q.State, flow: step.flow, node: q.Node, fields: reads}
	return step.authorize(q, spec, fields, grants)
}

// applies 核验自然人、对象和流程上下文，菜单由既有人事目录固定。
func (s fieldStep) applies(q policy.Request, subject string) bool {
	// 本人和业务办理人互斥，主体不明无法排除自办。
	if !independentPerson(subject) || !independentPerson(q.Actor) || (q.Actor == subject) != (s.duty == personal) {
		return false
	}
	// 企业、账套、有效期及对象上限继续由统一策略判定。
	if slices.ContainsFunc(q.Objects, blankKey) || !slices.Contains(s.states, q.State) || q.Flow != s.flow {
		return false
	}
	// 无流程不接受额外节点，有流程必须携带可信节点和经办人。
	if s.flow == "" {
		return q.Node == ""
	}
	return !blankKey(q.Node) && (s.flow == "submit" || independentPerson(q.Maker))
}

// reads 生成独立查看集合，不改写调用方请求或底层授权。
func (a FieldAccess) reads(q policy.Request, step fieldStep, fields map[string]string) map[string]string {
	// 读写路径互斥，空请求不代表全部字段。
	if len(fields) == 0 || step.edit && len(q.Fields) != 0 || !step.edit && (a.Data != nil || len(a.UpdateMask) != 0) {
		return nil
	}
	reads := make(map[string]string, len(fields))
	// 请求的每一个字段必须同时符合职责、用途和步骤。
	for key, use := range fields {
		// 不丢弃无权项再继续办理。
		if !a.permits(q, step, key, use) {
			return nil
		}
		reads[key] = fieldUse(key)
	}
	return a.withEvidence(step, reads)
}

// permits 不接受降级用途，只有办理步骤和明细范围均匹配时可改。
func (a FieldAccess) permits(q policy.Request, step fieldStep, key, use string) bool {
	limit := fieldLimits[key]
	// 未知资料和不适用职责均没有默认权限。
	if !step.duty.readable(key) || key == "verified" && !a.Verified || key == "entryResult" && q.State != "COMPLETED" {
		return false
	}
	// 混合资料必须有逐项归属，当面核对不能没有依据。
	if (needsSource(key) || q.Action == "inPerson") && len(a.Sources) == 0 {
		return false
	}
	// 查看原件与普通读取不能相互替代。
	if !step.edit {
		return use == fieldUse(key)
	}
	return a.editable(q.Action, key, limit.edit)
}

// editable 区分本人、代录、直接修改与审批申请，不能靠授权勾选扩展动作。
func (a FieldAccess) editable(action, key, editor string) bool {
	switch action {
	// 两种填写都必须在本次准填清单内，本人列另由职责上限约束。
	case "selfFill", "proxyFill":
		return editor == "proxyFill" && slices.Contains(a.Fillable, key)
	// 本人只能确认本人的内容或报错。
	case "selfConfirm":
		return key == "confirmation"
	// 改名送审不含改电话，电话直改也不能改名。
	case "requestName":
		return key == "name" || key == "changeProof"
	case "requestIdentity":
		return key == "identity.kind" || key == "identity.number" || key == "identity.photo" || key == "changeProof"
	case "requestCard":
		return key == "bank.name" || key == "bank.number" || key == "bank.photo"
	case "changePhone":
		return key == "phone"
	}
	return action == editor
}

// fieldUse 原件需要独立用途，不能用掩码或普通读取获得。
func fieldUse(key string) string {
	switch key {
	case "identity.photo", "bank.photo", "registration", "materials", "changeProof":
		return "original"
	}
	return "read"
}

// needsSource 复合文件与核验明细本身不能作为其归属的唯一证明。
func needsSource(key string) bool {
	return key == "registration" || key == "materials" || key == "changeProof" || key == "verification"
}

// withEvidence 将业务必看资料、实际核对范围和原件内容加入同一授权。
func (a FieldAccess) withEvidence(step fieldStep, reads map[string]string) map[string]string {
	// 必看项由动作决定，不能靠缩小请求字段绕过。
	for _, key := range step.required {
		reads[key] = fieldUse(key)
	}
	// 归属只接受已识别的基础资料，不能递归引用混合项。
	for _, key := range a.Sources {
		// 未知内容或越界内容使整份材料不可用。
		if !step.duty.readable(key) || needsSource(key) || key == "verified" || key == "entryResult" {
			return nil
		}
		reads[key] = fieldUse(key)
	}
	// 直接查看和混合材料里的岗位金额均须核工资权。
	if reads["history.salary"] != "" {
		reads["salary"] = "read"
	}
	return reads
}

// authorize 分别核验读写用途，但两者必须落在同一份完整授权上。
func (s fieldStep) authorize(q policy.Request, spec personnelSpec, fields map[string]string, grants []policy.Grant) bool {
	q, exact := catalogRequest(q, spec), exactNodeGrants(grants, spec.node)
	// 纯查看直接复用统一判定。
	if !s.edit {
		return policy.Decide(q, exact).Allowed
	}
	write, allowed := q, false
	write.Fields = fields
	// 逐份核准，任一适用拒绝均覆盖之前或之后的批准。
	for _, grant := range exact {
		one := []policy.Grant{grant}
		view, edit := policy.Decide(q, one), policy.Decide(write, one)
		// 一份拒绝即足以阻断。
		if view.Reason == policy.ReasonExplicitDeny || edit.Reason == policy.ReasonExplicitDeny {
			return false
		}
		allowed = allowed || view.Allowed && edit.Allowed
	}
	return allowed
}

// changes 核验掩码无重复且与实际叶子一一对应，显式清空也算写入。
func (a FieldAccess) changes() map[string]string {
	fields := make(map[string]string, len(a.UpdateMask))
	// 同一路径不得重复，父项、别名和通配符不在目录中。
	for _, path := range a.UpdateMask {
		// 仅接收目录中的唯一叶子。
		if fields[path] != "" || fieldLimits[path].viewers == 0 {
			return nil
		}
		fields[path] = "write"
	}
	// 多报、漏报和不合法的对象形状全部拒绝。
	if countFields(a.Data, "", fields) != len(fields) {
		return nil
	}
	return fields
}

// countFields 只遍历矩阵声明的两层结构，不接受点分键伪装对象。
func countFields(data map[string]any, prefix string, mask map[string]string) int {
	count := 0
	// 空对象和未命中掩码的子项都不能被忽略。
	for key, value := range data {
		// 禁止伪造层级。
		if key == "" || strings.Contains(key, ".") {
			return -1
		}
		// 子对象返回全部叶子的数量，非法分支立即阻断。
		n := countValue(prefix+key, value, mask)
		if n < 1 {
			return -1
		}
		count += n
	}
	return count
}

// countValue 只接收解码后的标量或一层子对象，数组及未知复合结构一律关闭。
func countValue(path string, value any, mask map[string]string) int {
	switch v := value.(type) {
	// 拒绝在标量处继续嵌套，限制递归层数。
	case map[string]any:
		if !strings.Contains(path, ".") {
			return countFields(v, path+".", mask)
		}
	// 保留零、空值与未提交的差别。
	case nil, bool, string, float64, json.Number:
		if mask[path] == "write" {
			return 1
		}
	}
	return -1
}
