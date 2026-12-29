// 填写和代录共用本人资料规则。照片识别仅提示，实际用途和缺件独立校验。
package service

import (
	"maps"
	"slices"
	"strings"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// EntryPhotos 原件服务核准的当前照片集合，双面同件另需明确勾选。
type EntryPhotos struct {
	Front int64 // 人像面
	Back  int64 // 国徽面
	Both  bool  // 已勾同件双面
	Page  int64 // 其他证件资料页
	Card  int64 // 工资卡照片
}

// MissingEntryFields 返回可直接定位的本人缺项，不含资料值。
type MissingEntryFields []string

// Error 错误正文不拼接任何输入值。
func (MissingEntryFields) Error() string { return "入职资料未交齐" }

// entryProfileKeys 本人输出、输入和任职变化核对共用同一份字段定义。
var entryProfileKeys = map[string]perstore.ProfileItems{
	"name": perstore.NameValue, "phone": perstore.PhoneValue, "identity.kind": perstore.IDValue, "identity.number": perstore.IDValue,
	"identity.photo": perstore.IDPhoto, "bank.name": perstore.CardValue, "bank.number": perstore.CardValue, "bank.photo": perstore.CardPhoto,
}

// selfFields 只复制本人可见字段，持卡人由姓名确定。
func selfFields(values map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range values {
		if entryProfileKeys[k] != 0 || k == "registration" || k == "materials" {
			out[k] = v
		}
	}
	return out
}

// writable 本人、代录和只读资料均受当前最小字段约束。
func (f EntryFacts) writable(key string) bool {
	if f.Plan.Stage != f.Form.Stage || !f.Form.CanEdit(key) {
		return false
	}
	if key == "registration" || key == "materials" {
		return true
	}
	return f.Plan.AllowChange(entryProfileKeys[key])
}

// disputeBlocks 未决异议拦截提交和确认，暂存仍受本步可写项约束。
func (f EntryFacts) disputeBlocks(action string) bool {
	return action != "SAVE" && (f.AnswerState == "CHECK" || f.AnswerState == "REOPEN")
}

// prepare 只接收当前步骤及精确字段掩码。
func (f EntryFacts) prepare(q SelfInput, rules ProfileRules) (EntryEdit, error) {
	form := f.Form
	if err := f.prepareGuard(form, q); err != nil {
		return EntryEdit{}, err
	}
	// 允许补交且只读重认时零修改，不能替他人重新填写。
	edit := EntryEdit{Target: q.Target, Request: q.Request, Values: selfFields(f.Values), Mask: slices.Clone(q.Mask), Submit: q.Truth, Confirm: maps.Clone(q.Confirm)}
	if err := f.applyFields(&edit, q.Values); err != nil {
		return EntryEdit{}, err
	}
	return f.validateEdit(edit, rules)
}

// prepareGuard 核对异议、版本、在审步骤和当前可写性。
func (f EntryFacts) prepareGuard(form data.EntryForm, q SelfInput) error {
	if f.disputeBlocks(q.Action) {
		return roles.ErrConflict
	}
	if form.Target != q.Target {
		return errSelfVersion
	}
	// 在审或审批受阻的资料变化必须先撤回或退回，不能直接覆盖原稿。
	if slices.Contains(perstore.FrozenEntryStages(), form.Stage) || form.Stage == "APPROVING" || form.Stage == "APPROVAL_BLOCKED" ||
		form.Stage != f.Plan.Stage && f.Plan.Stage == "RETURN_FIRST" {
		return errSelfInReview
	}
	if !form.Writable || form.Mode != "SELF" || form.Stage != f.Plan.Stage {
		return roles.ErrConflict
	}
	if form.Stage != "FILL" && form.Stage != "SUPPLEMENT" || q.Action != "SAVE" && (q.Action == "SUPPLEMENT") != (form.Stage == "SUPPLEMENT") {
		return roles.ErrForbidden
	}
	return nil
}

// validateEdit 先按正式格式规范化，再检查补交是否实际改变。
func (f EntryFacts) validateEdit(edit EntryEdit, rules ProfileRules) (EntryEdit, error) {
	if err := edit.normalize(f.Region, rules); err != nil {
		return EntryEdit{}, err
	}
	for _, key := range edit.Mask {
		if edit.Values[key] == f.Values[key] && !f.proxyPairChanged(edit, key) {
			return EntryEdit{}, roles.ErrConflict
		}
	}
	if edit.Submit && !f.reconfirmed(edit) {
		return EntryEdit{}, roles.ErrConflict
	}
	return edit, nil
}

// applyFields 不允许未知、重复、越权或空值覆盖。
func (f EntryFacts) applyFields(edit *EntryEdit, changes map[string]string) error {
	seen := map[string]bool{}
	for _, key := range edit.Mask {
		if err := f.fieldChange(key, changes, seen); err != nil {
			return err
		}
		edit.Values[key], seen[key] = changes[key], true
	}
	return nil
}

// fieldChange 已有资料项当前不可写时按状态冲突处理，未知字段仍按参数错误。
func (f EntryFacts) fieldChange(key string, changes map[string]string, seen map[string]bool) error {
	v, ok := changes[key]
	if !ok || seen[key] || v == "" {
		return roles.ErrInvalid
	}
	if f.writable(key) {
		return nil
	}
	if entryProfileKeys[key] != 0 || key == "registration" || key == "materials" {
		return roles.ErrConflict
	}
	return roles.ErrInvalid
}

// reconfirmed 只读项逐版认可，改动项可以是本次更新或先前已保存的新版本。
func (f EntryFacts) reconfirmed(edit EntryEdit) bool {
	content := f.Form.Content
	if f.Form.Stage == "SUPPLEMENT" && len(content.Returns) == 0 {
		return false
	}
	count := 0
	for key, item := range content.Returns {
		old := content.Fields[key]
		// 只读版必须准确，其他项必须曾经或正在改动。
		if item.ReadOnly {
			if !content.ArrangementConfirmation(key) && !f.readOnlyVersion(key, item) || edit.Confirm[key] != item.Edition {
				return false
			}
			count++
		} else if !f.writable(key) || old.Edition <= item.Edition && !slices.Contains(edit.Mask, key) {
			return false
		}
	}
	return count == len(edit.Confirm)
}

// readOnlyVersion 用工安排之外的只读项必须核对原个人字段版次。
func (f EntryFacts) readOnlyVersion(key string, item data.FormReturn) bool {
	content := f.Form.Content
	old := content.Fields[key]
	return (item.Reason > 0 || content.SharedConfirmation(key)) && entryProfileKeys[key] != 0 && old.Edition > 0 && old.Edition == item.Edition
}

// normalize 统一核实已提供字段，手机号和证件沿用共用资料规则。
func (e EntryEdit) normalize(region string, rules ProfileRules) error {
	s := ProfileService{Rules: rules}
	for key, raw := range e.Values {
		// 保存时允许某些未填写的值暂缺。
		if key == "phone" && raw != "" {
			local := strings.TrimPrefix(raw, "+"+strings.TrimPrefix(region, "+"))
			phone, err := s.phone(region, local)
			if err != nil {
				return err
			}
			e.Values[key] = phone
			continue
		}
		// 照片和证件类型等引用也不接受控制字符。
		if raw != "" && !e.clean(key, raw) {
			return roles.ErrInvalid
		}
	}
	return e.document(s)
}

// clean 正文按字符计长，卡号去普通空格后只认数字文本。
func (e EntryEdit) clean(key, raw string) bool {
	switch key {
	case "name", "bank.name":
		limit := 120
		if key == "bank.name" {
			limit = 60
		}
		text, ok := per.ProfileText(raw, limit)
		e.Values[key] = text
		return ok
	// 输入必须是普通空格分隔的数字串。
	case "bank.number":
		number := strings.ReplaceAll(raw, " ", "")
		e.Values[key] = number
		return len(number) >= 12 && len(number) <= 19 && per.ProfileDigits(number)
	default:
		text, ok := per.ProfileText(raw, 64)
		return ok && text == raw
	}
}

// document 有号码时必须同时用核准类型校验。
func (e EntryEdit) document(s ProfileService) error {
	kind, number := e.Values["identity.kind"], e.Values["identity.number"]
	if number != "" {
		if !s.validDocument(kind, number) {
			if kind != "" && kind != "CN_ID" {
				return errEntryDocument
			}
			return roles.ErrInvalid
		}
		e.Values["identity.number"] = per.DocumentNumber(kind, number)
	}
	return nil
}

// verify 识别不可用、模糊和比对差异留给 HR 逐项核验。
func (e EntryEdit) verify(p EntryPhotos) error {
	if !e.Submit {
		return nil
	}
	missing := e.missing()
	if e.Values["identity.kind"] == "CN_ID" && !p.Both {
		if p.Front > 0 && p.Back == 0 {
			missing = append(missing, "identity.back")
		}
		if p.Back > 0 && p.Front == 0 {
			missing = append(missing, "identity.front")
		}
	}
	// 优先报告可补齐的字段，再判定同件或证件形态冲突。
	if len(missing) > 0 {
		return missing
	}
	if p.Card <= 0 || p.Card == p.Page || p.Card == p.Front || p.Card == p.Back || !p.validID(e.Values["identity.kind"]) {
		return roles.ErrInvalid
	}
	return nil
}

// missing 按字段标识稳定排序，便于员工定位所有缺件。
func (e EntryEdit) missing() MissingEntryFields {
	var missing MissingEntryFields
	for key := range entryProfileKeys {
		if e.Values[key] == "" {
			missing = append(missing, key)
		}
	}
	slices.Sort(missing)
	return missing
}

// validID 同一份双面件不得同时声明另一张照片。
func (p EntryPhotos) validID(kind string) bool {
	if kind != "CN_ID" {
		return p.Page > 0 && p.Front == 0 && p.Back == 0 && !p.Both
	}
	if p.Page != 0 || p.Front <= 0 {
		return false
	}
	if p.Both {
		return p.Back == 0
	}
	return p.Back > 0 && p.Back != p.Front
}

// message 仅从固定字段表生成说明，不能把任意调用方字符串带出。
func (m MissingEntryFields) message() string {
	var keys []string
	for _, key := range m {
		if entryProfileKeys[key] != 0 || key == "identity.front" || key == "identity.back" {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	return "请补齐以下入职资料 " + strings.Join(keys, "、")
}

// proxyPairChanged 代录整项改错时允许带回未变化的配对值，不能借此完成未改的补交项。
func (f EntryFacts) proxyPairChanged(e EntryEdit, key string) bool {
	if f.Form.Mode != "PROXY" || f.Form.Stage == "SUPPLEMENT" {
		return false
	}
	pair := map[string]string{"bank.name": "bank.number", "bank.number": "bank.name", "identity.kind": "identity.number", "identity.number": "identity.kind"}
	other, ok := pair[key]
	return ok && slices.Contains(e.Mask, other) && e.Values[other] != f.Values[other]
}
