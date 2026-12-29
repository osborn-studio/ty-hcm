// 公司和单店复用资料授权目录。这里只核矩阵，不能代替五维授权。
package per

import "slices"

// FieldMatrix 五个职责列分别使用其查看动作名，叶子取 none、read 或 write（含看）。
type FieldMatrix map[string]map[string]string

// matrixDuties 对应 PRD 6.12 的五个可设置职责。专项核对不新增第六列。
var matrixDuties = map[fieldDuty]string{
	handling: "handle", approving: "approvalView", managing: "storeView", arriving: "arrivalView", personal: "selfView",
}

// InitialFieldMatrix 仅供首次设置，业务读取缺版时禁止回落到本表。
func InitialFieldMatrix() FieldMatrix {
	m := FieldMatrix{}
	// 逐列从同一份字段目录建立全矩阵。
	for duty, column := range matrixDuties {
		m[column] = map[string]string{}
		// 隐藏格也显式保存，便于检查缺失和差异。
		for key, limit := range fieldLimits {
			m[column][key] = limit.initialPermission(duty, key)
		}
	}
	return m
}

// initialPermission 初始值区分经办、本人填写、亲验和只读职责。
func (l fieldLimit) initialPermission(d fieldDuty, key string) string {
	// 没有默认查看权不因字段有编辑动作就放行。
	if l.viewers&d == 0 {
		return "none"
	}
	// 只有相应职责的办理动作能编辑。
	if l.edit != "" && fieldSteps[l.edit].duty == d || d == personal && (l.edit == "proxyFill" || key == "confirmation") {
		return "write"
	}
	return "read"
}

// Complete 校验五个完整列及目录内所有叶子，拒绝缺项和多余项。
func (m FieldMatrix) Complete() bool {
	if len(m) != len(matrixDuties) {
		return false
	}
	// 按固定列名取值，不采信外部指定的职责集合。
	for _, column := range matrixDuties {
		cells := m[column]
		if len(cells) != len(fieldLimits) {
			return false
		}
		// 每一项均须有明确的可识别值。
		for key := range fieldLimits {
			if value := cells[key]; value != "read" && value != "write" && value != "none" {
				return false
			}
		}
	}
	return true
}

// Allows 用业务动作映射职责列，调用方还须检查动作、主体、状态、字段用途和范围。
func (m FieldMatrix) Allows(action, key string, write bool) bool {
	step := fieldSteps[action]
	column := matrixDuties[step.duty]
	// 核对人仅在经办列的对应依据内只读，接收人只看固定四项。
	switch step.duty {
	case matchingName, checkingCard:
		if write || fieldLimits[key].viewers&step.duty == 0 {
			return false
		}
		column = "handle"
	case receiving:
		return !write && m["storeView"] != nil && fieldLimits[key].viewers&receiving != 0
	}
	// 不以读代改，任一写权限包含查看。
	right := m[column][key]
	return right == "write" || !write && right == "read"
}

// Valid 两级保存和业务读取均须检查每格硬上限与必要下限。
func (m FieldMatrix) Valid() bool {
	if !m.Complete() {
		return false
	}
	// 可调整查看的格子也不得借此获得新的修改动作。
	for duty, col := range matrixDuties {
		for key, right := range m[col] {
			if !matrixCellValid(duty, key, right) {
				return false
			}
		}
	}
	return true
}

// matrixCellValid 非办理人不能改原文，本人填写、上传和确认权不得被收回。
func matrixCellValid(d fieldDuty, key, right string) bool {
	initial := fieldLimits[key].initialPermission(d, key)
	// 已有的办理上限是该列唯一可改范围。
	if right == "write" {
		return initial == "write"
	}
	if d == personal && initial == "write" {
		return false
	}
	// 店长可独立开放指定只读资料，未列入的后台列不随之打开。
	if right == "read" {
		return d.readable(key)
	}
	return !mandatoryField(d, key)
}

// readable 定义可配置的查看上限，默认可见性仍由 initialPermission 单独决定。
func (d fieldDuty) readable(key string) bool {
	return fieldLimits[key].viewers&d != 0 || d == managing && optionalStoreView(key)
}

// optionalStoreView 本店负责人可单独获准的资料仍受动作及资料来源限制。
func optionalStoreView(key string) bool {
	switch key {
	case "salary", "history.salary", "identity.kind", "identity.number", "identity.photo",
		"bank.name", "bank.number", "bank.holder", "bank.photo", "exitReason", "exitExplanation":
		return true
	}
	return false
}

// mandatoryField 复用动作本身的查验和审批依据，专门核对另受经办列限制。
func mandatoryField(d fieldDuty, key string) bool {
	switch d {
	case handling:
		switch key {
		case "name", "phone", "identity.kind", "identity.number", "identity.photo", "registration", "materials",
			"bank.name", "bank.number", "bank.holder", "bank.photo", "salary", "company", "department", "store",
			"position", "date", "relation", "supervisor", "verification", "confirmation", "confirmationDetail", "proxyReason":
			return true
		}
	// 终审字段按审批动作的必需清单判断，不沿用普通经办的可见列。
	case approving:
		return slices.Contains(fieldSteps["approve"].required, key)
	case arriving:
		return slices.Contains(arrivalEvidence, key)
	case personal:
		return key == "fillHint"
	}
	return false
}

// FieldOptions 每种可提交状态都由保存校验判定，只为单选项提供中文锁定原因。
func FieldOptions(column, key string) ([]string, string) {
	for duty, name := range matrixDuties {
		if name != column {
			continue
		}
		var allowed []string
		for _, v := range []string{"none", "read", "write"} {
			if matrixCellValid(duty, key, v) {
				allowed = append(allowed, v)
			}
		}
		// 唯一允许的状态由系统固定，页面不再开放切换。
		if len(allowed) == 1 {
			return allowed, lockedField(allowed[0])
		}
		return allowed, ""
	}
	return nil, "未知职责"
}

// lockedField 根据唯一允许的状态解释上限或下限。
func lockedField(v string) string {
	switch v {
	case "none":
		return "该职责不能查看此资料"
	case "write":
		return "本人必填、上传或确认权限不能关闭"
	default:
		return "办理必需资料必须保留查看权限，不能修改原文"
	}
}
