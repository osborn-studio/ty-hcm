// 对当前获权查看的原文与原件引用逐项核对，函数不保留敏感值。
package per

import (
	"strings"
	"time"

	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// EntryForm 锁内解封的短期输入，不作为持久化对象或应答。
type EntryForm struct {
	Name     string      // 本人姓名
	Phone    string      // 带区号的规范手机号
	Document string      // 核准证件类型
	Number   string      // 证件号原文
	Proof    OriginalSet // 同一资料版的证件原件
	Bank     string      // 开户银行
	Holder   string      // 本人持卡姓名
	Card     string      // 文本卡号
	Photos   []Original  // 当前银行卡照片
}

// EntryFormat 由权威属地规则和本企业支持的其他证件类型提供，缺失不放行。
type EntryFormat struct {
	Phone    func(string) bool         // 已确认属地号码格式
	Document func(string, string) bool // 按真实种类核对其他证件
}

// Check 草稿允许未填，提交前必须在同一版本上检查文本和真实原件。
func (f EntryForm) Check(r EntryFormat) error {
	phone := strings.TrimPrefix(f.Phone, "+")
	if !entryText(f.Name, 120) || !decimalDigits(phone, 6, 15) || r.Phone == nil || !r.Phone(f.Phone) {
		return orgfacts.ErrInvalid
	}
	if !f.document(r) || !f.Proof.Valid("APPROVAL") {
		return orgfacts.ErrInvalid
	}
	if !entryText(f.Bank, 60) || f.Holder != f.Name || !decimalDigits(strings.ReplaceAll(f.Card, " ", ""), 12, 19) || !f.bankPhotos() {
		return orgfacts.ErrInvalid
	}
	return nil
}

// decimalDigits 只接受 ASCII 数字，避免全角字符和控制符进入识别依据。
func decimalDigits(s string, lo, hi int) bool {
	if len(s) < lo || len(s) > hi {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// document 类型须同时决定号码规则与原件组合。
func (f EntryForm) document(r EntryFormat) bool {
	if !entryText(f.Number, 64) || f.Document != f.Proof.Document || !issueKey(f.Document) {
		return false
	}
	if f.Document == "ID" {
		return !f.Proof.Other && residentID(f.Number)
	}
	return f.Proof.Other && r.Document != nil && r.Document(f.Document, f.Number)
}

// residentID 居民身份证的 17 位本体码、出生日期和最后一位校验码须一致。
func residentID(n string) bool {
	if len(n) != 18 || !decimalDigits(n[:17], 17, 17) || n[:6] == "000000" || n[14:17] == "000" {
		return false
	}
	birth, err := time.Parse("20060102", n[6:14])
	if err != nil || birth.Year() == 0 {
		return false
	}
	sum := 0
	for i, w := range [...]int{7, 9, 10, 5, 8, 4, 2, 1, 6, 3, 7, 9, 10, 5, 8, 4, 2} {
		sum += int(n[i]-'0') * w
	}
	return strings.EqualFold(n[17:], string("10X98765432"[sum%11]))
}

// bankPhotos 每幅卡照都必须有独立受控引用，不能拿证件副本凑数。
func (f EntryForm) bankPhotos() bool {
	if len(f.Photos) == 0 {
		return false
	}
	ids, secrets, uids := map[int64]bool{}, map[int64]bool{}, map[string]bool{}
	for _, v := range f.Proof.Files {
		ids[v.ID], secrets[v.Secret], uids[v.UID] = true, true, true
	}
	for _, v := range f.Photos {
		if !v.valid() || v.Category != "BANK_CARD" || ids[v.ID] || secrets[v.Secret] || uids[v.UID] {
			return false
		}
		ids[v.ID], secrets[v.Secret], uids[v.UID] = true, true, true
	}
	return true
}
