// 照片齐全和工资卡格式独立于识别结果。
package per

import (
	"strings"
	"unicode"

	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// PhotoSet 只取已验权、验真并可用的原件编号。
type PhotoSet struct {
	Front         int64 // 人像面
	Back          int64 // 国徽面
	Both          int64 // 合在同一文件
	Confirmed     bool  // 上传人勾选双面
	OtherDocument bool  // 其他证件
	Info          int64 // 姓名、照片和号码所在页
	Bank          int64 // 可核卡号的照片
}

// Complete 判断当前单据是否满足照片收齐条件。
func (s PhotoSet) Complete() bool {
	if s.Bank <= 0 {
		return false
	}
	if s.OtherDocument {
		return s.Info > 0 && s.Info != s.Bank
	}
	if s.Both > 0 && s.Both != s.Bank && s.Confirmed {
		return true
	}
	return s.Front > 0 && s.Back > 0 && s.Front != s.Back && s.Front != s.Bank && s.Back != s.Bank
}

// PayCard 全组只在受控写入前使用。
type PayCard struct {
	Holder string `json:"-"` // 从可信员工姓名取得
	Bank   string `json:"-"` // 开户银行
	Number string `json:"-"` // 未做整数转换的完整卡号
}

// NewPayCard 不接受另填持卡人，卡号只移除普通空格。
func NewPayCard(employee, bank, number string) (PayCard, error) {
	c := PayCard{strings.TrimSpace(employee), strings.TrimSpace(bank), strings.ReplaceAll(number, " ", "")}
	if strings.ContainsFunc(employee, unicode.IsControl) || strings.ContainsFunc(bank, unicode.IsControl) ||
		!validPhotoText(c.Holder, 120) || !validPhotoText(c.Bank, 60) || len(c.Number) < 12 || len(c.Number) > 19 {
		return PayCard{}, orgfacts.ErrInvalid
	}
	// 拒绝全角数字、字母及非空格分隔符。
	for _, n := range c.Number {
		if n < '0' || n > '9' {
			return PayCard{}, orgfacts.ErrInvalid
		}
	}
	return c, nil
}
