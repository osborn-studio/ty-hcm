// Package per 提供人事草稿字段与受控材料引用的领域校验。
package per

import (
	"strings"
	"unicode/utf8"

	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// NotePatch 表示字段掩码中一次可选的备注修改。
type NotePatch struct {
	Value   *string // 待写入的备注原文，nil 表示未传值。
	Clear   bool    // 是否明确请求清空备注。
	Confirm bool    // 是否单独确认清空操作。
}

// MaterialRef 标识受控材料及其完整核准来源链。
type MaterialRef struct {
	Tenant        int64  // 企业稳定编号。
	Book          int64  // 已授权账套编号。
	Revision      int64  // 人事修订编号。
	Binding       int64  // 原人及原身份绑定编号。
	File          int64  // 受控文件编号。
	Source        string // 核准来源标识。
	SourceVersion string // 保留前导零的来源版本。
	FileVersion   string // 保留前导零的文件版本。
	Digest        string // 材料内容的 SHA-256 小写十六进制摘要。
}

// Apply 将备注补丁应用到原值。
func (p NotePatch) Apply(old string, writable bool) (string, error) {
	// 明确清空走独立的确认与授权路径。
	if p.Clear {
		return p.applyClear(old, writable)
	}
	// 未传值时不触碰原备注。
	if p.Value == nil {
		return old, nil
	}
	// 传值时执行写权与原文校验。
	return p.applyValue(old, writable)
}

// applyClear 在单独确认且获权时清空备注。
func (p NotePatch) applyClear(old string, writable bool) (string, error) {
	// 清空必须单独确认，且不能与传值同时出现。
	if !p.Confirm || p.Value != nil {
		return old, orgfacts.ErrInvalid
	}
	// 清空同样要求独立字段写权。
	if !writable {
		return old, orgfacts.ErrForbidden
	}
	return "", nil
}

// applyValue 在获权且文本有效时写入备注原文。
func (p NotePatch) applyValue(old string, writable bool) (string, error) {
	// 每次实际写入都要求独立字段写权。
	if !writable {
		return old, orgfacts.ErrForbidden
	}
	// 写值必须通过文本内容与长度校验。
	if !validNoteText(*p.Value) {
		return old, orgfacts.ErrInvalid
	}
	return *p.Value, nil
}

// Matches 核对实际材料引用是否与核准引用完全一致。
func (r MaterialRef) Matches(actual MaterialRef) bool {
	// 引用自身必须先具备全部有效维度。
	if !r.validNumbers() || !r.validText() {
		return false
	}
	// 所有维度使用严格相等比较，不做 trim 或数字归一化。
	return r == actual
}

// validNumbers 检查材料链上的全部编号是否为正数。
func (r MaterialRef) validNumbers() bool {
	return r.Tenant > 0 && r.Book > 0 && r.Revision > 0 && r.Binding > 0 && r.File > 0
}

// validText 检查材料链上的全部字符串维度是否有效。
func (r MaterialRef) validText() bool {
	return validMaterialToken(r.Source) && validMaterialToken(r.SourceVersion) &&
		validMaterialToken(r.FileVersion) && validMaterialDigest(r.Digest)
}

// validMaterialDigest 检查摘要是否恰好为六十四位小写十六进制。
func validMaterialDigest(value string) bool {
	// SHA-256 十六进制编码固定为六十四字节。
	if len(value) != 64 {
		return false
	}
	// 逐字节排除大写及非十六进制字符。
	for i := 0; i < len(value); i++ {
		// 数字及小写 a 至 f 是唯一合法字符。
		if (value[i] >= '0' && value[i] <= '9') || (value[i] >= 'a' && value[i] <= 'f') {
			continue
		}
		return false
	}
	return true
}

// validMaterialToken 检查来源或版本是否为最长六十四字符的有效原文。
func validMaterialToken(value string) bool {
	return value != "" && strings.TrimSpace(value) == value && utf8.ValidString(value) &&
		!strings.ContainsRune(value, 0) && utf8.RuneCountInString(value) <= 64
}

// validNoteText 检查备注是否为可持久化的原始文本。
func validNoteText(value string) bool {
	// 非法 UTF-8 和 NUL 均不能进入草稿。
	if !utf8.ValidString(value) || strings.ContainsRune(value, '\x00') {
		return false
	}
	// 全空白及任何首尾 Unicode 空白均须拒绝。
	trimmed := strings.TrimSpace(value)
	if trimmed == "" || trimmed != value {
		return false
	}
	// 掩码与占位符不能替代敏感原值写回。
	if isMaskedNote(value) || isPlaceholderNote(value) {
		return false
	}
	// 字符上限按 Unicode 码点计数，避免按字节误拒中文。
	return utf8.RuneCountInString(value) <= 500
}

// isMaskedNote 识别纯掩码及文本中连续三个以上的掩码字符。
func isMaskedNote(value string) bool {
	maskRun := 0
	onlyMasks := true
	// 连续掩码片段无论位于何处都不得写回。
	for _, r := range value {
		// 普通字符会中断掩码片段，并排除纯掩码形态。
		if !strings.ContainsRune("*•●×", r) {
			onlyMasks = false
			maskRun = 0
			continue
		}
		maskRun++
		// 三个及以上连续掩码字符按脱敏值处理。
		if maskRun >= 3 {
			return true
		}
	}
	return onlyMasks
}

// isPlaceholderNote 识别常见的中英文空值占位词。
func isPlaceholderNote(value string) bool {
	// 英文占位词按大小写不敏感处理。
	switch strings.ToLower(value) {
	case "-", "--", "n/a", "null", "undefined", "placeholder", "masked", "[masked]", "<masked>",
		"无", "暂无", "待定", "待填写", "待补充", "占位符", "已脱敏", "已隐藏":
		return true
	default:
		return false
	}
}
