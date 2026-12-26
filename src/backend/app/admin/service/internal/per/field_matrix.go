// 公司和单店复用资料授权目录。这里只核矩阵，不能代替五维授权。
package per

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
