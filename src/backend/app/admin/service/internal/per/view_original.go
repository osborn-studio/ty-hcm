// 证件种类和逐件清单均由冻结修订提供。审批人不能因查证件而取得银行卡照片。
package per

import "strings"

// 登记表和其他材料属于核验原件，不并入证件或银行卡集合。
const (
	CategoryEntryForm = "ENTRY_FORM" // 入职登记表原件
	CategoryOther     = "OTHER"      // 其他材料原件
)

// Original 单人副本稳定定位，不固化密钥轮换前的行版。
type Original struct {
	ID       int64  // 原件号
	Edition  int64  // 文件版
	Secret   int64  // 密文编号
	UID      string // 密文不变编号
	Category string // 受控槽位
	Scope    string // 本件的使用事项
}

// OriginalSet 审批须包含完整证件集合。非审批按已经获权的单件读取。
type OriginalSet struct {
	Document  string     // 当前证件种类
	Other     bool       // 是否非身份证
	Confirmed bool       // 是否已明确勾选双面同件
	Files     []Original // 按冻结修订的稳定顺序
}

// Valid 按职责验清单，证件两面必须独立或明确同件。
func (s OriginalSet) Valid(purpose string) bool {
	if s.Document == "OLD_STAFF" || s.Document == "PROFILE_PROOF" {
		return s.validProof(purpose)
	}
	if len(s.Files) == 0 || !s.Files[0].valid() {
		return false
	}
	if purpose == "APPROVAL" {
		return strings.TrimSpace(s.Document) != "" && s.required()
	}
	return len(s.Files) == 1 && singleOriginalAllowed(purpose, s.Files[0].Category)
}

// validProof 原册供核验人查看，资料更正供审批人查看，均只接受单件证明。
func (s OriginalSet) validProof(purpose string) bool {
	allowed := s.Document == "OLD_STAFF" && purpose == "VERIFY" || s.Document == "PROFILE_PROOF" && purpose == "APPROVAL"
	return allowed && !s.Other && !s.Confirmed && len(s.Files) == 1 && s.Files[0].Category == "PROOF" && s.Files[0].located()
}

// singleOriginalAllowed 只在单件原件已通过基本校验后检查用途和类别。
func singleOriginalAllowed(purpose, category string) bool {
	switch purpose {
	case "NAME":
		return category != "BANK_CARD" && !materialCategory(category)
	case "PREVIEW", "DETAIL", "OWNER":
		return !materialCategory(category)
	case "CARD":
		return category == "BANK_CARD"
	case "VERIFY", "SELF":
		return true
	}
	return false
}

// materialCategory 登记表和其他材料只按核验用途逐件查看，不混入审批或普通预览。
func materialCategory(category string) bool {
	return category == CategoryEntryForm || category == CategoryOther
}

// required 身份证的正反面可以明确合为一件，其他证件只认资料页。
func (s OriginalSet) required() bool {
	first := s.Files[0]
	if s.Other {
		return !s.Confirmed && s.pages()
	}
	if len(s.Files) == 1 {
		return s.Confirmed && first.Category == "ID_BOTH"
	}
	if len(s.Files) != 2 {
		return false
	}
	// 清单按正反面核齐，摘要保留原先顺序。
	other := s.Files[1]
	return !s.Confirmed && other.valid() && first.ID != other.ID && first.Secret != other.Secret && first.UID != other.UID &&
		((first.Category == "ID_FRONT" && other.Category == "ID_BACK") || (first.Category == "ID_BACK" && other.Category == "ID_FRONT"))
}

// pages 其他证件至少一份资料页，逐份校验关联，不能借银行卡或重复件补齐集合。
func (s OriginalSet) pages() bool {
	assets, secrets := make(map[int64]bool), make(map[int64]bool)
	uids := make(map[string]bool)
	for _, file := range s.Files {
		if !file.valid() || file.Category != "ID_INFO" || assets[file.ID] || secrets[file.Secret] || uids[file.UID] {
			return false
		}
		assets[file.ID], secrets[file.Secret], uids[file.UID] = true, true, true
	}
	return true
}

// valid 未知材料分类拒绝，下游授权仍需覆盖混合内容的所有字段。
func (f Original) valid() bool {
	if !f.located() {
		return false
	}
	switch f.Category {
	case "ID_FRONT", "ID_BACK", "ID_BOTH", "ID_INFO", "BANK_CARD", CategoryEntryForm, CategoryOther:
		return true
	}
	return false
}

// IdentityCategory 待到岗阶段只允许重看证件页，不开放工资卡等其他受控原件。
func IdentityCategory(category string) bool {
	switch category {
	case "ID_FRONT", "ID_BACK", "ID_BOTH", "ID_INFO":
		return true
	}
	return false
}

// OriginalField 原件查看权限落在已有资料字段，不另立并行动作或新表。
func OriginalField(category string) string {
	switch category {
	case "BANK_CARD":
		return "bank.photo"
	case CategoryEntryForm:
		return "registration"
	case CategoryOther:
		return "materials"
	}
	return "identity.photo"
}

// OriginalBytes 复用 0020 的全内容验真，只信任归单时已规范化的扩展名。
func OriginalBytes(extension string, body []byte) bool {
	ext, err := CheckMaterial("original."+extension, body)
	return err == nil && ext == extension
}

// located 原件必须能同时定位资产版本、密文和受控用途。
func (f Original) located() bool {
	return f.ID > 0 && f.Edition > 0 && f.Secret > 0 && strings.TrimSpace(f.UID) != "" && strings.TrimSpace(f.Scope) != ""
}

// AttachmentFields 无法拆分的登记表和其他材料共用完整查看范围，按叶子区分原件和普通读取。
func AttachmentFields(category string) map[string]string {
	if !materialCategory(category) {
		return nil
	}
	fields := map[string]string{}
	// 附件可夹带另一类别的内容，两个原件用途均不可省略。
	for _, key := range []string{"identity.kind", "identity.number", "identity.photo", "bank.name",
		"bank.number", "bank.holder", "bank.photo", "salary", "registration", "materials"} {
		fields[key] = fieldUse(key)
	}
	return fields
}
