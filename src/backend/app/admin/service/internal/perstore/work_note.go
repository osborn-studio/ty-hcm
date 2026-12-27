// 工作备注与旧名册入口共用受限正文筛查，拒绝时不在错误里拼入原始值。
package perstore

import (
	"math"
	"regexp"
	"strings"
	"unicode"

	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// noteNumber 排除连续号码和纯金额，保留报销等非工资场景的普通数值。
var noteNumber = regexp.MustCompile(`\p{N}{6}|^[\p{N}.,，．+-]+$`)

// noteRate 金额后直接带工资单位的简写也要在去掉分隔符前拒绝。
var noteRate = regexp.MustCompile(`\p{N}[[:space:]]*(?:元[[:space:]]*)?[/／][[:space:]]*(月|天|日|小时|时|年)`)

// noteDay 只识别完整日期，数字连续时不能把号码中间的日期替换掉。
var noteDay = regexp.MustCompile(`[0-9]{4}(?:-[0-9]{2}-[0-9]{2}|\.[0-9]{2}\.[0-9]{2}|/[0-9]{2}/[0-9]{2}|年[0-9]{2}月[0-9]{2}日)`)

// noteDayParts 仅在核对日期的临时副本里转换格式。
var noteDayParts = strings.NewReplacer(".", "-", "/", "-", "年", "-", "月", "-", "日", "")

// noteLeft 与 noteRight 排除紧邻编号和由日期形态拼成的卡号、手机号。
var noteLeft = regexp.MustCompile(`(?:\p{N}|\p{N}{3}[\s./-]+)$`)
var noteRight = regexp.MustCompile(`^(?:\p{N}|[\s./-]+\p{N}{3})`)

// noteDates 只忽略确实存在的独立公历日期，保留相邻日期间的分隔符。
func noteDates(value string) string {
	var result strings.Builder
	last := 0
	for _, pos := range noteDay.FindAllStringIndex(value, -1) {
		i, j := pos[0], pos[1]
		if noteLeft.MatchString(value[:i]) || noteRight.MatchString(value[j:]) {
			continue
		}
		day := noteDayParts.Replace(value[i:j])
		if _, err := per.BusinessPeriod(day, ""); err != nil {
			continue
		}
		// 日期本身不受限，前后的内容仍须完整检查。
		result.WriteString(value[last:i])
		result.WriteString("日期")
		last = j
	}
	result.WriteString(value[last:])
	return result.String()
}

// noteDocument 有证件或卡号标签和具体编码才拦截，不拒绝资料交接说明。
var noteDocument = regexp.MustCompile(`(?:证件号?|身份证号?|卡号|银行卡号?|护照号?|手机号|passport|bankcard)[:：=]?[a-z\p{N}]{4,}`)

// noteDashes 输入法生成的连字符先统一，避免数字前后借日期格式断开。
var noteDashes = strings.NewReplacer("－", "-", "\u2010", "-", "\u2011", "-", "\u2212", "-")

// restrictedNote 排除星号、不可见控制字符，保留项目符号的普通用法。
func restrictedNote(value string) bool {
	var compact strings.Builder
	for _, r := range noteDates(noteDashes.Replace(value)) {
		if r == '\n' || r == '\r' || r == '\t' {
			continue
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || strings.ContainsRune("*＊﹡∗", r) {
			return true
		}
		// 分隔符不能把卡、证件和手机分成多段。
		if !unicode.IsSpace(r) && !unicode.Is(unicode.Sc, r) && !strings.ContainsRune("-_()（）/／–—•●.．,，", r) {
			compact.WriteRune(r)
		}
	}
	s := strings.ToLower(compact.String())
	return noteRate.MatchString(value) || noteNumber.MatchString(s) || noteDocument.MatchString(s) || noteSalary(s)
}

// monthAmount 每月交接次数等小数值只在标明元时作为金额处理。
var monthAmount = regexp.MustCompile(`\p{N}{4}`)

// noteSalary 工资、计酬等表述要与金额同时出现，不靠单个“元”字判断。
func noteSalary(s string) bool {
	if strings.IndexFunc(s, unicode.IsNumber) < 0 && !strings.ContainsAny(s, "零〇一二三四五六七八九十壹贰叁肆伍陆柒捌玖拾佰仟百千万") {
		return false
	}
	if strings.ContainsAny(s, "薪酬") {
		return true
	}
	for _, tag := range []string{"工资", "调资", "salary", "月收入", "税前", "税后", "到手", "待遇"} {
		if strings.Contains(s, tag) {
			return true
		}
	}
	return strings.Contains(s, "每月") && (strings.Contains(s, "元") || monthAmount.MatchString(s))
}

// noteValue 新旧入口先复用明确清空、占位和长度校验，再核对受限正文。
func noteValue(p per.NotePatch, old string, writable bool) (string, error) {
	v, err := p.Apply(old, writable)
	if err != nil {
		return "", rosterNoteError(err)
	}
	if p.Value != nil && restrictedNote(v) {
		return "", roles.ErrInvalid
	}
	return v, nil
}

// WorkNoteState 仅由锁内当前工作、访问判定和最新备注组成。
type WorkNoteState struct {
	Employment int64  // 工作行号
	Edition    int64  // 前版号，未写过为零
	Day        string // 查看日
	Today      string // 公司当地业务日
	Active     bool   // 当前工作在职
	Historical bool   // 原单或历史只读入口
	Writable   bool   // 0012 当前独立备注写权
}

// WorkNoteChange 只接收当前工作上的独立 note 掩码。
type WorkNoteChange struct {
	Employment int64         // 当前请求工作
	Previous   *int64        // 旧备注版本，首次新增不填
	Mask       string        // 唯一字段
	Patch      per.NotePatch // 原值更新或明确清空
}

// WorkNoteVersion 仅在已核权内存中使用。持久化须另用受控密文引用。
type WorkNoteVersion struct {
	Employment  int64  // 本次工作
	Edition     int64  // 按工作递增的独立版本
	On          string // 生效业务日
	Value       string // 仅在受控内存持有
	Unavailable bool   // 正文受限时仅提示暂不可显示，不等同明确清空
	Cleared     bool   // 明确清空，不能退回前版
	Legacy      bool   // 来自原人员字段
	Proven      bool   // 原人员字段已核归属、有效日期和版本
}

// Next 仅计算追加行，不更新人员表，不拿人员版本充当备注版本。
func (q WorkNoteChange) Next(s WorkNoteState) (WorkNoteVersion, error) {
	if !s.Active || s.Historical || s.Day != s.Today || !s.Writable {
		return WorkNoteVersion{}, roles.ErrForbidden
	}
	if _, err := per.BusinessPeriod(s.Day, ""); err != nil {
		return WorkNoteVersion{}, roles.ErrInvalid
	}
	if s.Employment < 1 || q.Employment != s.Employment || !q.matches(s.Edition) {
		return WorkNoteVersion{}, roles.ErrConflict
	}
	// 写值不能同时确认清空；空补丁不是新增版本。
	if q.Mask != rosterNoteMask || q.Patch.Clear != q.Patch.Confirm || !q.Patch.Clear && q.Patch.Value == nil {
		return WorkNoteVersion{}, roles.ErrInvalid
	}
	value, err := noteValue(q.Patch, "", s.Writable)
	if err != nil {
		return WorkNoteVersion{}, err
	}
	return WorkNoteVersion{Employment: s.Employment, Edition: s.Edition + 1, On: s.Today, Value: value, Cleared: q.Patch.Clear}, nil
}

// matches 仅在锁内查明确无原版时允许首次新增。
func (q WorkNoteChange) matches(edition int64) bool {
	if edition == 0 {
		return q.Previous == nil && !q.Patch.Clear
	}
	return edition > 0 && edition < math.MaxInt64 && q.Previous != nil && *q.Previous == edition
}

// NoteAt 先按工作和可证归属过滤，只返回查询日已生效的最高版。
func NoteAt(rows []WorkNoteVersion, employment int64, day string) (WorkNoteVersion, error) {
	if _, err := per.BusinessPeriod(day, ""); err != nil || employment < 1 {
		return WorkNoteVersion{}, roles.ErrInvalid
	}
	result, seen := WorkNoteVersion{}, map[int64]bool{}
	for _, row := range rows {
		if row.Employment != employment || row.Legacy && !row.Proven {
			continue
		}
		// 错误的归属时间、重复版本均不能用上一版猜测当时内容。
		if !row.valid() || seen[row.Edition] {
			return WorkNoteVersion{}, roles.ErrConflict
		}
		seen[row.Edition] = true
		if row.On <= day && row.Edition > result.Edition {
			result = row
		}
	}
	return result.visible()
}

// valid 仅接受明确的有效业务日和正版本。
func (v WorkNoteVersion) valid() bool {
	_, err := per.BusinessPeriod(v.On, "")
	return err == nil && v.Edition > 0
}

// visible 已清空的版本和查无记录都不带旧值，异常敏感原文保持封闭。
func (v WorkNoteVersion) visible() (WorkNoteVersion, error) {
	if v.Unavailable || v.Cleared || v.Edition == 0 {
		v.Value = ""
		return v, nil
	}
	p := per.NotePatch{Value: &v.Value}
	if _, err := noteValue(p, "", true); err != nil {
		v.Value, v.Unavailable = "", true
	}
	return v, nil
}
