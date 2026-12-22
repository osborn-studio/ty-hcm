// Package per 验证人事草稿字段与受控材料引用的校验规则。
package per

import (
	"errors"
	"strings"
	"testing"

	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// TestPERDraftNoteUnchanged 验证未传值且未清空时保留原备注。
func TestPERDraftNoteUnchanged(t *testing.T) {
	// 无写权不影响未提交字段的保持不变语义。
	got, err := (NotePatch{}).Apply("原备注", false)
	if err != nil || got != "原备注" {
		t.Fatalf("Apply() = (%q, %v), 期望 (原备注, nil)", got, err)
	}
}

// TestPERDraftNoteClear 验证明确清空须同时确认并具备写权。
func TestPERDraftNoteClear(t *testing.T) {
	// 已确认且获权的清空返回空字符串。
	got, err := (NotePatch{Clear: true, Confirm: true}).Apply("原备注", true)
	if err != nil || got != "" {
		t.Fatalf("明确清空 = (%q, %v), 期望 (空字符串, nil)", got, err)
	}
	// 越权清空不得抹除原值。
	got, err = (NotePatch{Clear: true, Confirm: true}).Apply("原备注", false)
	if !errors.Is(err, orgfacts.ErrForbidden) || got != "原备注" {
		t.Fatalf("越权清空 = (%q, %v), 期望保留原值并返回 ErrForbidden", got, err)
	}
}

// TestPERDraftNoteClearInvalid 验证清空请求缺少确认或同时传值时无效。
func TestPERDraftNoteClearInvalid(t *testing.T) {
	// 合成补丁覆盖未确认及清空与传值互斥规则。
	value := "新备注"
	tests := []NotePatch{
		{Clear: true},
		{Clear: true, Value: &value},
		{Clear: true, Confirm: true, Value: &value},
	}
	for _, patch := range tests {
		// 无效补丁必须保留原值并返回参数错误。
		got, err := patch.Apply("原备注", true)
		if !errors.Is(err, orgfacts.ErrInvalid) || got != "原备注" {
			t.Fatalf("无效清空补丁 %+v = (%q, %v), 期望保留原值并返回 ErrInvalid", patch, got, err)
		}
	}
}

// TestPERDraftNoteTextInvalid 验证备注不得为空白或含非法文本边界。
func TestPERDraftNoteTextInvalid(t *testing.T) {
	// 合成文本覆盖 Unicode 空白、非法编码和 NUL。
	tests := []string{"", " \t\n", " 原备注", "原备注\u00a0", "原\x00备注", string([]byte{0xff})}
	for _, value := range tests {
		// 所有非法文本均保留原值并返回参数错误。
		got, err := (NotePatch{Value: &value}).Apply("原备注", true)
		if !errors.Is(err, orgfacts.ErrInvalid) || got != "原备注" {
			t.Fatalf("非法备注 %q = (%q, %v), 期望保留原值并返回 ErrInvalid", value, got, err)
		}
	}
}

// TestPERDraftNoteTextLength 验证五百字边界按 Unicode 字符而非字节计算。
func TestPERDraftNoteTextLength(t *testing.T) {
	// 恰好五百字可以完整写入。
	value := strings.Repeat("界", 500)
	got, err := (NotePatch{Value: &value}).Apply("原备注", true)
	if err != nil || got != value {
		t.Fatalf("五百字备注写入失败: (%q, %v)", got, err)
	}
	// 五百零一字必须拒绝并保留原值。
	value = strings.Repeat("界", 501)
	got, err = (NotePatch{Value: &value}).Apply("原备注", true)
	if !errors.Is(err, orgfacts.ErrInvalid) || got != "原备注" {
		t.Fatalf("超限备注 = (%q, %v), 期望保留原值并返回 ErrInvalid", got, err)
	}
}

// TestPERDraftNoteMaskedOrPlaceholder 验证掩码和占位符不能冒充备注原文。
func TestPERDraftNoteMaskedOrPlaceholder(t *testing.T) {
	// 合成值覆盖纯掩码、文本内掩码及中英文占位词。
	tests := []string{"********", "138****5678", "••••••", "[MASKED]", "待填写", "N/A", "null", "-"}
	for _, value := range tests {
		// 掩码与占位符必须保留原值并返回参数错误。
		got, err := (NotePatch{Value: &value}).Apply("原备注", true)
		if !errors.Is(err, orgfacts.ErrInvalid) || got != "原备注" {
			t.Fatalf("掩码或占位符 %q = (%q, %v), 期望保留原值并返回 ErrInvalid", value, got, err)
		}
	}
	// 普通文本中的单个星号不构成掩码。
	value := "备注中的*号不是掩码"
	got, err := (NotePatch{Value: &value}).Apply("原备注", true)
	if err != nil || got != value {
		t.Fatalf("普通星号文本 = (%q, %v), 期望 (%q, nil)", got, err, value)
	}
}

// validDraftMaterialRef 返回带前导零版本的合成受控材料引用。
func validDraftMaterialRef() MaterialRef {
	return MaterialRef{
		Tenant: 11, Book: 22, Revision: 33, Binding: 44, File: 55,
		Source: "001-recruit", SourceVersion: "0007", FileVersion: "009",
		Digest: strings.Repeat("a", 64),
	}
}

// changedDraftMaterialRef 返回按指定方式篡改的材料引用。
func changedDraftMaterialRef(change func(*MaterialRef)) MaterialRef {
	ref := validDraftMaterialRef()
	change(&ref)
	return ref
}

// TestPERDraftMaterialExactMatch 验证所有维度严格匹配并保留版本前导零。
func TestPERDraftMaterialExactMatch(t *testing.T) {
	// 完全相同的有效引用应匹配。
	ref := validDraftMaterialRef()
	if !ref.Matches(ref) {
		t.Fatal("带前导零的相同材料引用应匹配")
	}
	// 合成反例覆盖错人、跨账、伪来源及各类错版本。
	tests := map[string]MaterialRef{
		"错人":       changedDraftMaterialRef(func(r *MaterialRef) { r.Binding++ }),
		"跨账":       changedDraftMaterialRef(func(r *MaterialRef) { r.Book++ }),
		"伪来源":      changedDraftMaterialRef(func(r *MaterialRef) { r.Source = "forged" }),
		"错修订":      changedDraftMaterialRef(func(r *MaterialRef) { r.Revision++ }),
		"来源版本去前导零": changedDraftMaterialRef(func(r *MaterialRef) { r.SourceVersion = "7" }),
		"文件版本去前导零": changedDraftMaterialRef(func(r *MaterialRef) { r.FileVersion = "9" }),
	}
	for name, actual := range tests {
		// 任一维度变化都必须拒绝。
		if ref.Matches(actual) {
			t.Errorf("%s的材料引用不应匹配", name)
		}
	}
}

// TestPERDraftMaterialRequiredDimensions 验证所有编号为正数且字符串维度非空。
func TestPERDraftMaterialRequiredDimensions(t *testing.T) {
	// 每个无效引用都与自身比较，以排除零值自匹配。
	tests := map[string]MaterialRef{
		"企业为零":   changedDraftMaterialRef(func(r *MaterialRef) { r.Tenant = 0 }),
		"账套为负":   changedDraftMaterialRef(func(r *MaterialRef) { r.Book = -1 }),
		"修订为零":   changedDraftMaterialRef(func(r *MaterialRef) { r.Revision = 0 }),
		"绑定为零":   changedDraftMaterialRef(func(r *MaterialRef) { r.Binding = 0 }),
		"文件为负":   changedDraftMaterialRef(func(r *MaterialRef) { r.File = -1 }),
		"来源为空":   changedDraftMaterialRef(func(r *MaterialRef) { r.Source = "" }),
		"来源版本为空": changedDraftMaterialRef(func(r *MaterialRef) { r.SourceVersion = "" }),
		"文件版本为空": changedDraftMaterialRef(func(r *MaterialRef) { r.FileVersion = "" }),
		"摘要为空":   changedDraftMaterialRef(func(r *MaterialRef) { r.Digest = "" }),
	}
	for name, ref := range tests {
		// 缺失任一维度均不得匹配。
		if ref.Matches(ref) {
			t.Errorf("%s的引用不应匹配", name)
		}
	}
}

// TestPERDraftMaterialTokenBounds 验证来源与版本保留原文且最长六十四字符。
func TestPERDraftMaterialTokenBounds(t *testing.T) {
	// 六十四字符及前导零均可严格匹配。
	ref := validDraftMaterialRef()
	ref.Source = strings.Repeat("来", 64)
	ref.SourceVersion, ref.FileVersion = strings.Repeat("0", 63)+"7", strings.Repeat("0", 63)+"9"
	if !ref.Matches(ref) {
		t.Fatal("六十四字符的来源与版本应匹配")
	}
	// 超限或含非法文本边界的标识均无效。
	tests := map[string]MaterialRef{
		"来源超限":   changedDraftMaterialRef(func(r *MaterialRef) { r.Source = strings.Repeat("来", 65) }),
		"来源版本超限": changedDraftMaterialRef(func(r *MaterialRef) { r.SourceVersion = strings.Repeat("0", 65) }),
		"文件版本超限": changedDraftMaterialRef(func(r *MaterialRef) { r.FileVersion = strings.Repeat("0", 65) }),
		"来源首尾空白": changedDraftMaterialRef(func(r *MaterialRef) { r.Source = " 001-recruit" }),
		"版本含NUL": changedDraftMaterialRef(func(r *MaterialRef) { r.FileVersion = "00\x009" }),
	}
	for name, invalid := range tests {
		if invalid.Matches(invalid) {
			t.Errorf("%s不应匹配", name)
		}
	}
}

// TestPERDraftMaterialDigest 验证摘要为六十四位小写十六进制。
func TestPERDraftMaterialDigest(t *testing.T) {
	// 数字及 a 至 f 组成的六十四位摘要有效。
	ref := validDraftMaterialRef()
	ref.Digest = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	if !ref.Matches(ref) {
		t.Fatal("六十四位小写十六进制摘要应匹配")
	}
	// 合成摘要覆盖长度不足、超长、大写及非法字符。
	tests := map[string]MaterialRef{
		"长度不足": changedDraftMaterialRef(func(r *MaterialRef) { r.Digest = strings.Repeat("a", 63) }),
		"长度过长": changedDraftMaterialRef(func(r *MaterialRef) { r.Digest = strings.Repeat("a", 65) }),
		"大写摘要": changedDraftMaterialRef(func(r *MaterialRef) { r.Digest = strings.Repeat("A", 64) }),
		"非法字符": changedDraftMaterialRef(func(r *MaterialRef) { r.Digest = strings.Repeat("g", 64) }),
	}
	for name, invalid := range tests {
		if invalid.Matches(invalid) {
			t.Errorf("%s不应匹配", name)
		}
	}
}

// TestPERDraftNoteWrite 验证获权写值及越权写值的错误分类。
func TestPERDraftNoteWrite(t *testing.T) {
	// 有写权时写入调用方提交的新值。
	value := "新备注"
	got, err := (NotePatch{Value: &value}).Apply("原备注", true)
	if err != nil || got != value {
		t.Fatalf("获权写值 = (%q, %v), 期望 (%q, nil)", got, err, value)
	}
	// 无写权时拒绝覆盖并保留原值。
	got, err = (NotePatch{Value: &value}).Apply("原备注", false)
	if !errors.Is(err, orgfacts.ErrForbidden) || got != "原备注" {
		t.Fatalf("越权写值 = (%q, %v), 期望保留原值并返回 ErrForbidden", got, err)
	}
}
