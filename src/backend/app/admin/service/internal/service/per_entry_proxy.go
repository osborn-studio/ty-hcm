// 转代录、改回本人及代录内容校验统一走经办授权，不借本人身份。
package service

import (
	"context"
	"maps"
	"slices"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ProxyInput 只允许代录选择、说明及明示修改的字段。
type ProxyInput struct {
	Checked    map[string]int64  // 经办核过的本版只读项
	Target     data.FormTarget   // 当前办理版本
	Request    string            // 命令请求号
	Action     string            // 切换、保存或提交
	Reason     ProxyReason       // 进入代录时必填
	Correction string            `json:"-"` // 处理本人异议时的更正说明
	Mask       []string          // 代录变更字段
	Values     map[string]string `json:"-"` // 本次录入的值
}

// ProxyScope 上游持锁复查原经办、逐项资格及其他在职公司。
type ProxyScope struct {
	Actor     ReviewActor       // 实际经办
	Facts     EntryFacts        // 已核现况
	Review    EntryVerification // 相关核验和确认信息
	Permitted []string          // 有权更正的字段
}

// ProxyChange 操作人和时间由命令写入，禁止页面指定。
type ProxyChange struct {
	Unchanged  []string          // 配对重封的未改项，不能清除本人异议
	Request    string            // 当前请求
	Action     string            // 实际命令
	Reason     ProxyReason       // 代录原因
	Correction string            `json:"-"` // 本次异议更正说明
	Edit       EntryEdit         // 已核实的新值
	Review     EntryVerification // 变更后确认和核验
}

// ProxyPort 同一事务核权、复核原件用途、密封及写入。
type ProxyPort interface {
	// LockProxy 持锁核实当前经办人、步骤及原值。
	LockProxy(context.Context, *ent.Tx, data.FormTarget) (ProxyScope, error)
	// ProxyFiles 复用本人填报的附件核准规则。
	ProxyFiles(context.Context, *ent.Tx, data.FormTarget, map[string]string) (EntryPhotos, error)
	// RecordProxy 密封原因与新值，记录旧版依赖并调用 data.RecordEntryReview。
	RecordProxy(context.Context, *ent.Tx, ProxyScope, ProxyChange) error
}

// ProxyService 无上传、识别和审批执行能力。
type ProxyService struct {
	Port  ProxyPort    // 既有受控服务
	Rules ProfileRules // 属地及证件规则
}

// Change 代录不能免核员工原件及卡，也不能把代录改成实际审批。
func (s ProxyService) Change(ctx context.Context, tx *ent.Tx, in ProxyInput) error {
	_, err := personnelAction(ctx, func(ctx context.Context) (bool, error) {
		if tx == nil || s.Port == nil || s.Rules == nil || !entryRequest.MatchString(in.Request) {
			return false, roles.ErrInvalid
		}
		// 仅服务端装入经办及核准范围。
		k, err := s.Port.LockProxy(ctx, tx, in.Target)
		if err != nil {
			return false, err
		}
		if !k.allows(in) {
			return false, roles.ErrForbidden
		}
		return s.record(ctx, tx, k, in)
	})
	return err
}

// record 整个命令先完成字段、本人范围和原件复核，再写受控值。
func (s ProxyService) record(ctx context.Context, tx *ent.Tx, k ProxyScope, in ProxyInput) (bool, error) {
	change, err := k.prepare(in, s.Rules)
	if err != nil {
		return false, err
	}
	if err = s.checkFiles(ctx, tx, change); err != nil {
		return false, err
	}
	err = s.Port.RecordProxy(ctx, tx, k, change)
	return err == nil, err
}

// allows 不能由仅有到岗查验资格的员工代核工资卡。
func (k ProxyScope) allows(q ProxyInput) bool {
	a, f := k.Actor, k.Facts.Form
	return a.Handle && a.proxyItems(q) && a.Stamp().valid() && k.Review.Owner == a.Stamp() && q.Target == f.Target &&
		k.Review.Stage == f.Stage && k.Facts.Plan.Stage == f.Stage && k.Review.Mode == f.Mode
}

// proxyItems 整单提交核全套项目，局部保存只复核本次实际接触的资料。
func (a ReviewActor) proxyItems(q ProxyInput) bool {
	if q.Action == "PROXY_SUBMIT" {
		return a.Card && a.Original
	}
	// 只有办理权时也可切换填写方式或改手机号。
	for _, field := range q.Mask {
		switch field {
		case "identity.kind", "identity.number", "identity.photo", "registration", "materials":
			if !a.Original {
				return false
			}
		case "bank.name", "bank.number", "bank.photo":
			if !a.Card {
				return false
			}
		}
	}
	return true
}

// prepare 不在事务成功前改变已冻结的原记录。
func (k ProxyScope) prepare(q ProxyInput, rules ProfileRules) (ProxyChange, error) {
	v := k.Review
	v.Results, v.Generations = maps.Clone(v.Results), maps.Clone(v.Generations)
	out := ProxyChange{Request: q.Request, Action: q.Action, Correction: q.Correction, Review: v}
	if q.Action == "TO_PROXY" || q.Action == "TO_SELF" {
		return out.toggle(q)
	}
	if q.Action != "PROXY_SAVE" && q.Action != "PROXY_SUBMIT" || v.Mode != "PROXY" || q.Reason != (ProxyReason{}) {
		return ProxyChange{}, roles.ErrInvalid
	}
	// 核验及审批退回只能改由 HR 代录的单。
	edit, err := k.fields(q, rules)
	if err != nil {
		return ProxyChange{}, err
	}
	for _, key := range edit.Mask {
		if edit.Values[key] == k.Facts.Values[key] {
			out.Unchanged = append(out.Unchanged, key)
		}
	}
	return out.applyEdit(edit)
}

// applyEdit 只对实际变化的项目作废旧核验。
func (out ProxyChange) applyEdit(edit EntryEdit) (ProxyChange, error) {
	if len(edit.Mask) > 0 {
		changed := slices.DeleteFunc(slices.Clone(edit.Mask), func(key string) bool { return slices.Contains(out.Unchanged, key) })
		if err := out.Review.Changed(changed); err != nil {
			return ProxyChange{}, err
		}
	}
	out.Edit = edit
	if edit.Submit {
		// 未逐项纠正本人异议，不能仅靠说明或改动其他字段重新签署。
		if out.Review.Answer.State == "CHECK" || out.Review.Answer.State == "REOPEN" {
			return ProxyChange{}, roles.ErrConflict
		}
		out.Review.Stage = "VERIFY"
	}
	return out, nil
}

// toggle 切换填写方时保留原值，作废旧确认。
func (c ProxyChange) toggle(q ProxyInput) (ProxyChange, error) {
	v := &c.Review
	if len(q.Mask)+len(q.Values)+len(q.Checked) > 0 || v.Stage != "FILL" && v.Stage != "SUPPLEMENT" {
		return ProxyChange{}, roles.ErrConflict
	}
	mode := "SELF"
	if q.Action == "TO_PROXY" {
		// 共用现值报错或待重认时，切换填写人不能绕过本人意见。
		if v.Answer.State != "" {
			return ProxyChange{}, roles.ErrConflict
		}
		mode = "PROXY"
	}
	// 切换和直接发起复用相同原因约束。
	reason, ok := q.Reason.normal(mode)
	if !ok || mode == v.Mode {
		return ProxyChange{}, roles.ErrInvalid
	}
	c.Reason, v.Mode = reason, mode
	v.resetAnswer(nil)
	v.Version++
	return c, nil
}

// fields 待核验和审批退回可由原经办改代录内容，共用资料依然只读。
func (k ProxyScope) fields(q ProxyInput, rules ProfileRules) (EntryEdit, error) {
	f := k.Facts
	if f.Form.Stage == "VERIFY" || f.Form.Stage == "RETURNED" {
		f.Form.Stage, f.Plan.Stage = "FILL", "FILL"
		f.Form.Allowed = k.Permitted
	}
	if f.Form.Stage != "FILL" && f.Form.Stage != "SUPPLEMENT" || len(q.Mask) != len(q.Values) {
		return EntryEdit{}, roles.ErrConflict
	}
	// 只允许切换命令选择代录原因，修改时不能覆盖。
	e := EntryEdit{Target: q.Target, Request: q.Request, Mask: slices.Clone(q.Mask), Values: q.existing(f.Values), Submit: q.Action == "PROXY_SUBMIT"}
	e.Confirm = maps.Clone(q.Checked)
	if !e.Submit && (len(e.Mask) == 0 || len(e.Confirm) > 0) {
		return EntryEdit{}, roles.ErrInvalid
	}
	if err := f.applyFields(&e, q.Values); err != nil {
		return EntryEdit{}, err
	}
	// 整卡和证件须成对提交，其中一项未变不影响另一项实际改正。
	return f.validateEdit(e, rules)
}

// existing 保存单项时不带出其他原件或工资卡，证件类型与号码仍须合验。
func (q ProxyInput) existing(values map[string]string) map[string]string {
	if q.Action == "PROXY_SUBMIT" {
		return selfFields(values)
	}
	if slices.Contains(q.Mask, "identity.kind") || slices.Contains(q.Mask, "identity.number") {
		return map[string]string{"identity.kind": values["identity.kind"], "identity.number": values["identity.number"]}
	}
	return map[string]string{}
}

// checkFiles 切换不接受新件，代录与本人交件的规则相同。
func (s ProxyService) checkFiles(ctx context.Context, tx *ent.Tx, c ProxyChange) error {
	if !c.Edit.Submit && c.Edit.Values["identity.photo"] == "" && c.Edit.Values["bank.photo"] == "" &&
		c.Edit.Values["registration"] == "" && c.Edit.Values["materials"] == "" {
		return nil
	}
	files, err := s.Port.ProxyFiles(ctx, tx, c.Edit.Target, c.Edit.Values)
	if err != nil {
		return err
	}
	return c.Edit.verify(files)
}
