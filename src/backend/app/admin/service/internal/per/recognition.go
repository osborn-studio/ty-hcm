// 本地读数只产生固定提示，不持有原图、修改录入值或代替人工决定。
package per

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// PhotoField 标识逐项核对对象。
type PhotoField string

const (
	IDName     PhotoField = "ID_NAME"     // 证件姓名
	IDType     PhotoField = "ID_TYPE"     // 证件类别
	IDNumber   PhotoField = "ID_NUMBER"   // 完整证件号
	IDExpiry   PhotoField = "ID_EXPIRY"   // 有效期
	CardBank   PhotoField = "CARD_BANK"   // 开户行
	CardNumber PhotoField = "CARD_NUMBER" // 卡号
	CardHolder PhotoField = "CARD_HOLDER" // 固定为员工本人
	PhoneCheck PhotoField = "PHONE"       // 人工电话核实
)

// PhotoResult 是允许流入提示和核验记录的封闭集合。
type PhotoResult string

const (
	Same         PhotoResult = "一致"     // 读数相同
	Different    PhotoResult = "不一致"    // 含误读待查
	Obscured     PhotoResult = "看不清"    // 缺角、反光或无法辨认
	Unprinted    PhotoResult = "卡上没有姓名" // 需要向本人核实
	CurrentID    PhotoResult = "没有过期"   // 含截止当天
	ExpiredID    PhotoResult = "已过期"    // 入职时已失效
	NoComparison PhotoResult = "不用比对"   // 不在照片上
	NoReading    PhotoResult = "没有识别"   // 转人工
)

// PhotoTarget 由业务层从授权的当前版本提供，持卡人只能取员工姓名。
type PhotoTarget struct {
	Field         PhotoField // 本次只比较一个资料项
	OtherDocument bool       // 非居民身份证件
	Value         string     `json:"-"` // 已核准格式的录入值
	Start         string     `json:"-"` // 待入职自然日
}

// Observation 只承载进程内的单项原始读数。
type Observation struct {
	Text        string `json:"-"` // 合成或受控引擎原文
	Obscured    bool   // 即便猜出读数，也按缺角或反光提示
	NoName      bool   // 确认卡面没有印姓名
	Unavailable bool   // 无可用识别结果
}

// Bounded 超出单项最大长度或包含无效字符的读数仅保留质量标识。
func (o Observation) Bounded() Observation {
	if o.Unavailable {
		return Observation{Unavailable: true}
	}
	if o.Obscured || (o.Text != "" && !validPhotoText(o.Text, 120)) {
		return Observation{Obscured: true}
	}
	return o
}

// PhotoHint 仅供已获对应字段权限的使用方显示。
type PhotoHint struct {
	Field  PhotoField  // 核对项
	Source string      // 需要对照的材料
	Result PhotoResult // 固定结果
}

// Source 返回人工核对位置，无效项不推断。
func (p PhotoTarget) Source() string {
	switch p.Field {
	case CardBank, CardNumber, CardHolder:
		return "银行卡照片"
	case IDName, IDType, IDNumber, IDExpiry:
		if p.OtherDocument {
			return "证件资料页，到岗核对实物"
		}
		// 有效期只对照国徽面。
		if p.Field == IDExpiry {
			return "身份证国徽面"
		}
		return "身份证人像面"
	case PhoneCheck:
		return "电话核实"
	}
	return ""
}

// Automatic 只允许本批已核准种类的照片进入识别。
func (p PhotoTarget) Automatic() bool {
	return !p.OtherDocument && p.Field != PhoneCheck && p.Source() != ""
}

// Compare 比对失败或未启用时不要求员工重拍，也不自动修改原值。
func (p PhotoTarget) Compare(o Observation) (PhotoHint, error) {
	o = o.Bounded()
	h := PhotoHint{Field: p.Field, Source: p.Source(), Result: NoReading}
	if h.Source == "" || !p.validInput(o) {
		return PhotoHint{}, orgfacts.ErrInvalid
	}
	// 人工项与无法辨认的结果分开提示。
	switch {
	case p.Field == PhoneCheck:
		h.Result = NoComparison
	case !p.Automatic() || o.Unavailable:
		return h, nil
	// 清晰卡面缺少可靠姓名候选时先交 HR 确认是否印名。
	case p.Field == CardHolder && o == (Observation{}):
		return h, nil
	case p.Field == IDExpiry:
		h.Result = o.expiry(p.Start)
	default:
		h.Result = o.match(p)
	}
	return h, nil
}

// validInput 未识别时不要求提取录入原文。
func (p PhotoTarget) validInput(o Observation) bool {
	if !p.Automatic() || o.Unavailable {
		return true
	}
	if p.Field == IDExpiry {
		_, err := parseDay(p.Start)
		return err == nil
	}
	return strings.TrimSpace(p.Value) != ""
}

// expiry 日期格式严格，缺角或错误日期不得认作长期有效。
func (o Observation) expiry(day string) PhotoResult {
	if o.Obscured || o.NoName {
		return Obscured
	}
	if o.Text == "长期" {
		return CurrentID
	}
	// 短日期或不存在的公历日交人工。
	if _, err := parseDay(o.Text); err != nil {
		return Obscured
	}
	if o.Text < day {
		return ExpiredID
	}
	return CurrentID
}

// match 不做相似度推断。卡号按文本忽略空格。
func (o Observation) match(p PhotoTarget) PhotoResult {
	if o.Obscured {
		return Obscured
	}
	if o.NoName && p.Field == CardHolder && o.Text == "" {
		return Unprinted
	}
	// 读数不得覆盖提交值。
	value := strings.TrimSpace(o.Text)
	if p.Field == CardNumber {
		value = strings.ReplaceAll(value, " ", "")
	}
	if o.NoName || !validPhotoText(value, 120) {
		return Obscured
	}
	if value == p.Value {
		return Same
	}
	return Different
}

// Exception 区分异常与普通人工核对。
func (h PhotoHint) Exception() bool {
	return h.Result == Different || h.Result == Obscured || h.Result == Unprinted || h.Result == ExpiredID
}

// Reminder 员工只收到异常提示，不附加识别原文。
func (h PhotoHint) Reminder() string {
	switch h.Result {
	case Different:
		return "请核对填写内容和照片"
	case Obscured:
		return "照片看不清，建议重拍"
	case Unprinted:
		return "卡上没有姓名，HR 将向你核实"
	case ExpiredID:
		return "入职时证件已过期，请更新证件"
	}
	return ""
}

// PrioritizePhotos 将异常前置，组内保留原始次序。
func PrioritizePhotos(rows []PhotoHint) {
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].Exception() && !rows[j].Exception() })
}

// validPhotoText 按字符计数，控制字符及非法编码均拒绝。
func validPhotoText(s string, max int) bool {
	return s != "" && utf8.ValidString(s) && !strings.ContainsFunc(s, unicode.IsControl) && utf8.RuneCountInString(s) <= max
}
