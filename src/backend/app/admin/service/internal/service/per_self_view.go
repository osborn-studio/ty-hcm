// 员工端只展示本人内容、可见安排与下一步，不带核验、查重和审批内部材料。
package service

import (
	"context"
	"go-wind-admin/app/admin/service/internal/directory"
	"slices"
	"strings"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// SelfOffer 本人只读的用工安排。
type SelfOffer struct {
	Company       string // 公司
	Store         uint32 // 门店
	Position      string // 岗位
	Department    string // 部门
	Worksite      string // 地点
	Supervisor    string // 上级
	Employment    string // 用工类型
	Start         string // 当前入职日
	PreviousStart string // 改期前入职日
	ProbationEnd  string // 试用结束日期
	NoProbation   bool   // 无试用期
	Amount        string // 总额
	Currency      string // 币种
	Unit          string // 计薪单位
}

// SelfView 仅返回当前有效的本人投影。
type SelfView struct {
	Page           directory.EntryPage // 本人获权办理记录与名称
	reauthenticate bool                // 提交代次更新后才通知重登。
	Target         data.FormTarget     // 防旧页覆盖
	Stage          string              // 本人可见阶段
	Message        string              // 办理进度
	Next           string              // 下一步处理方
	Actions        []string            // 本人操作
	Staff          string              // 办成后实发工号
	Offer          SelfOffer           // 只读安排
	Allowed        []string            // 本步可改字段
	Values         map[string]string   // 本人已保存资料
	Reasons        map[string]string   // 补交原因
	Confirm        map[string]int64    // 需要重认的只读版本
}

// Read 先读状态，取消后绝不请求详情，详情另复验会话。
func (s SelfService) Read(ctx context.Context, tx *ent.Tx, token string, id int64) (SelfView, error) {
	return personnelAction(ctx, func(ctx context.Context) (SelfView, error) {
		q := SelfInput{Token: token, Target: data.FormTarget{Case: id}, Action: "STATUS"}
		_, f, err := s.load(ctx, tx, q)
		if err != nil {
			return SelfView{}, err
		}
		if f.Reauthenticate {
			return SelfView{reauthenticate: true}, nil
		}
		if f.Form.Stage == "CANCELLED" {
			return f.view()
		}
		// 只给仍持有本单详情资格的本人看安排。
		q.Action = "DETAIL"
		_, f, err = s.load(ctx, tx, q)
		if err != nil {
			return SelfView{}, err
		}
		return f.view()
	})
}

// view 输出字段显式列出，日期过期不会自动更换阶段。
func (f EntryFacts) view() (SelfView, error) {
	v := SelfView{Stage: f.Form.Stage, Next: "HR", Target: f.Form.Target}
	if err := v.status(f); err != nil {
		return SelfView{}, err
	}
	if v.Stage == "CANCELLED" || v.Stage == "TERMINATED" {
		return v, nil
	}
	// 编制、工资组及审批意见均不在此投影内。
	v.Page = f.Page
	a := f.Offer
	v.Offer = SelfOffer{Company: a.Company, Store: a.Store, Position: a.Position, Department: a.Department, Worksite: a.Worksite,
		Supervisor: a.Supervisor, Employment: a.Employment, Start: a.Start, PreviousStart: f.PreviousStart, ProbationEnd: a.ProbationEnd,
		NoProbation: a.NoProbation, Amount: a.Amount, Currency: a.Currency, Unit: a.Unit}
	v.Values, v.Target = selfFields(f.Values), f.Form.Target
	if err := v.supplements(f); err != nil {
		return SelfView{}, err
	}
	v.responseActions(f)
	return v, nil
}

// responseActions 代录后本人可核对但不开放修改，未处理的异议须等 HR 核实。
func (v *SelfView) responseActions(f EntryFacts) {
	review := EntryVerification{Stage: f.Form.Stage, Mode: f.Form.Mode, Reopened: f.Reopened}
	if f.disputeBlocks("CONFIRM") && (v.Stage == "FILL" || v.Stage == "SUPPLEMENT" || review.responseOpen()) {
		v.Next, v.Message, v.Confirm = "HR", "等待 HR 核实", nil
		v.Actions = slices.DeleteFunc(v.Actions, f.disputeBlocks)
		return
	}
	// 本人只能回应当前仍开放的任务。
	if !f.CanRespond || !review.responseOpen() {
		return
	}
	if f.Form.Mode == "PROXY" || f.Reopened {
		v.Actions = []string{"CONFIRM", "DISPUTE"}
	} else if len(v.Confirm) > 0 {
		v.Actions = append(v.Actions, "DISPUTE")
	}
}

// selfMessages 对本人不公开办理受阻的内部意见和核查资料。
var selfMessages = map[string]string{
	"VERIFY": "等待 HR 核验", "RETURNED": "等待 HR 处理", "PENDING": "公司正在审批", "APPROVING": "公司正在审批", "APPROVAL_BLOCKED": "公司正在审批",
	"ARRIVAL": "待到岗", "RESULT_UNKNOWN": "公司正在核实办理结果", "DATE_PENDING": "公司正在核实办理结果", "DATE_APPROVING": "公司正在审批",
	"BLOCKED": "正在办理", "DATE_BLOCKED": "公司正在核实入职日期", "TERMINATED": "本次入职未办成，请联系 HR",
	"CANCELLED": "这次入职已取消，如果已经到岗，马上联系 HR", "COMPLETED": "已入职",
}

// status 只有已办理成功的原单可返回实发工号。
func (v *SelfView) status(f EntryFacts) error {
	if v.Stage == "FILL" || v.Stage == "SUPPLEMENT" {
		return v.filling(f)
	}
	// 改期结束后本人仍处于待到岗，原日和当前日由安排单独给出。
	switch v.Stage {
	case "DATE_APPROVED", "DATE_RETURNED", "DATE_WITHDRAWN", "DATE_STOPPED":
		v.Stage = "ARRIVAL"
	}
	// 只在有实到事实时说明已经报到。
	v.Message = selfMessages[v.Stage]
	if f.ArrivalState == "REPORT" {
		v.reportedMessage()
	}
	if v.Message == "" {
		return roles.ErrInvalid
	}
	if v.Stage == "APPROVAL_BLOCKED" {
		v.Stage = "APPROVING"
	}
	return v.result(f)
}

// reportedMessage 只说明本人已经报到，不泄露内部锁期或处置依据。
func (v *SelfView) reportedMessage() {
	switch v.Stage {
	case "CANCELLED", "TERMINATED":
		v.Message = "已报到，入职未办成，请联系 HR"
	case "ARRIVAL":
		v.Message = "已报到，等待 HR 办理"
	case "BLOCKED", "DATE_BLOCKED", "DATE_PENDING", "DATE_APPROVING", "RESULT_UNKNOWN":
		v.Message = "已报到，" + v.Message
	}
}

// result 终态不再指向下一位办理人。
func (v *SelfView) result(f EntryFacts) error {
	if v.Stage == "COMPLETED" {
		if _, err := per.BusinessKey(f.Staff); err != nil {
			return roles.ErrConflict
		}
		v.Staff = f.Staff
	}
	if v.Stage == "COMPLETED" || v.Stage == "TERMINATED" || v.Stage == "CANCELLED" {
		v.Next = ""
	}
	return nil
}

// filling 切换代录后本人仍可读，不能拿旧页继续编辑。
func (v *SelfView) filling(f EntryFacts) error {
	v.Message = "等待 HR 处理"
	if f.Form.Mode == "PROXY" {
		v.Message = "HR 正在代录"
		return nil
	}
	if f.Form.Mode != "SELF" || !f.Form.Writable || f.Plan.Stage != v.Stage {
		return nil
	}
	// 同一表单只有当前步骤的操作可见。
	v.Next, v.Message, v.Actions = "SELF", "待填写", []string{"SAVE", "SUBMIT"}
	if v.Stage == "SUPPLEMENT" {
		v.Message, v.Actions = "待补交", []string{"SAVE", "SUPPLEMENT"}
	}
	v.editable(f)
	return nil
}

// editable 只需确认时不提供空保存。
func (v *SelfView) editable(f EntryFacts) {
	for _, key := range f.Form.Allowed {
		if f.writable(key) {
			v.Allowed = append(v.Allowed, key)
		}
	}
	if len(v.Allowed) == 0 {
		v.Actions = v.Actions[1:]
	}
}

// supplements 每项只给本人的退补原因，禁止透出其余审批意见。
func (v *SelfView) supplements(f EntryFacts) error {
	if v.Next != "SELF" || v.Stage != "SUPPLEMENT" && (v.Stage != "FILL" || len(f.Form.Content.Returns) == 0) {
		return nil
	}
	if len(f.Form.Content.Returns) == 0 {
		return roles.ErrConflict
	}
	v.Reasons, v.Confirm = map[string]string{}, map[string]int64{}
	for key, item := range f.Form.Content.Returns {
		reason, ok := f.returnReasons(key, item)
		// 补交项与重认项不可混用。
		if !ok || !v.expected(f, key, item) {
			return roles.ErrConflict
		}
		// 第一次沿用没有退回也没有变化，只列为待确认。
		if reason != "" {
			v.Reasons[key] = reason
		}
	}
	return nil
}

// expected 员工看到的只读重认项必须与现值一致。
func (v *SelfView) expected(f EntryFacts, key string, item data.FormReturn) bool {
	if !item.ReadOnly {
		return slices.Contains(v.Allowed, key)
	}
	if !f.Form.Content.ArrangementConfirmation(key) && (entryProfileKeys[key] == 0 || item.Edition <= 0 || item.Edition != f.Form.Content.Fields[key].Edition) {
		return false
	}
	v.Confirm[key] = item.Edition
	return true
}

// returnReasons 核验原因按原提交顺序合并，不附加审批意见或未退回项。
func (f EntryFacts) returnReasons(key string, item data.FormReturn) (string, bool) {
	if f.Form.Content.RetakePhoto(key) {
		return "原工作已截止，请重新拍摄并上传", len(item.More) == 0
	}
	if item.Recollect && f.Form.CanEdit(key) {
		return "在职范围已变化，请重新填写资料并重拍证件和银行卡", true
	}
	// 只显示安排变化提示，不投影工资组、免占依据等内部字段。
	if f.Form.Content.ArrangementConfirmation(key) {
		return "用工安排已变化，请重新核对并确认", true
	}
	if f.Form.Content.SharedConfirmation(key) {
		return f.sharedReason(), len(item.More) == 0
	}
	return f.manualReasons(item)
}

// sharedReason 在用资料要再核对的原因。待填写时只是沿用，资料没有变，不写原因。
func (f EntryFacts) sharedReason() string {
	switch {
	case f.Form.Content.Retake:
		return "原工作已截止，请重新核对并确认"
	case f.Form.Stage == "FILL":
		return ""
	default:
		return "在用资料已变化，请核对并确认"
	}
}

// manualReasons 手工退补只投影本单有效说明，系统提示不借用密文原因。
func (f EntryFacts) manualReasons(item data.FormReturn) (string, bool) {
	reasons := make([]string, 0, 1+len(item.More))
	for _, id := range append([]int64{item.Reason}, item.More...) {
		text, ok := per.ProfileText(f.Reasons[id], 500)
		if !ok || id <= 0 {
			return "", false
		}
		reasons = append(reasons, text)
	}
	return strings.Join(reasons, "\n"), true
}
