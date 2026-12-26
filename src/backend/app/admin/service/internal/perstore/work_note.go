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

// noteNumber 拒绝连续编号、独立数值和金额，保留正常日期或交接时间的文本语义。
var noteNumber = regexp.MustCompile(`\p{N}(?:[.．,，]*\p{N}){5}|^[\p{N}.,，．+-]+$|\p{N}+[.．]\p{N}{1,2}([^\p{N}]|$)`)

// noteRate 金额后直接带工资单位的简写也要在去掉分隔符前拒绝。
var noteRate = regexp.MustCompile(`\p{N}[[:space:]]*[/／][[:space:]]*(月|天|日|小时|时|年)`)

// noteDay 只识别完整独立的公历日期，不能把一串号码的一部分替换掉。
var noteDay = regexp.MustCompile(`(?:^|[^\p{N}])([0-9]{4}-[0-9]{2}-[0-9]{2})(?:[^\p{N}]|$)`)

// noteDates 用于风险筛查的临时副本，仅略过真实日期，原备注保持原样。
func noteDates(value string) string {
	return noteDay.ReplaceAllStringFunc(value, func(part string) string {
		day := noteDay.FindStringSubmatch(part)[1]
		if _, err := per.BusinessPeriod(day, ""); err != nil {
			return part
		}
		return strings.Replace(part, day, "日期", 1)
	})
}

// restrictedNote 先排除掩码、不可见控制与货币符号，再检查去分隔符后的疑似号码。
func restrictedNote(value string) bool {
	var compact strings.Builder
	for _, r := range noteDates(value) {
		if unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Sc, r) || strings.ContainsRune("*＊﹡∗●•", r) {
			return true
		}
		// 手机、卡号和证件不能靠分隔符绕过检查。
		if !unicode.IsSpace(r) && !strings.ContainsRune("-_()（）/–—", r) {
			compact.WriteRune(r)
		}
	}
	s := strings.ToLower(compact.String())
	return noteRate.MatchString(value) || noteNumber.MatchString(s) || notePrivateText(s)
}

// notePrivateText 受限字段标签后既可能是号码，也可能是非数字证件内容。
func notePrivateText(s string) bool {
	for _, key := range []string{"证件号", "身份证", "卡号", "银行卡", "护照", "手机号", "工资金额", "salary", "passport", "bankcard"} {
		if strings.Contains(s, key) {
			return true
		}
	}
	// 带有金额语义的中英文大小写数字亦不得混入备注。
	if !strings.ContainsAny(s, "薪酬元圆块萬万千仟") && !strings.Contains(s, "工资") && !strings.Contains(s, "调资") && !strings.Contains(s, "证件") {
		return false
	}
	return strings.IndexFunc(s, unicode.IsNumber) >= 0 || strings.ContainsAny(s, "零〇一二三四五六七八九十壹贰叁肆伍陆柒捌玖拾佰仟百千万")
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
	Employment int64  // 本次工作
	Edition    int64  // 按工作递增的独立版本
	On         string // 生效业务日
	Value      string // 仅在受控内存持有
	Cleared    bool   // 明确清空，不能退回前版
	Legacy     bool   // 来自原人员字段
	Proven     bool   // 原人员字段已核归属、有效日期和版本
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
	if v.Cleared || v.Edition == 0 {
		v.Value = ""
		return v, nil
	}
	p := per.NotePatch{Value: &v.Value}
	if _, err := noteValue(p, "", true); err != nil {
		return WorkNoteVersion{}, roles.ErrConflict
	}
	return v, nil
}
