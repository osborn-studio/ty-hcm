package agentread

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// maxText 每项文字的上限，和命令行再次清洗时的上限相同。
const maxText = 200

// plain 清洗别人录入的文字：去掉控制字符和改变文字方向的字符，空白并成一个空格，过长截断。
func plain(raw string) string {
	text := strings.Join(strings.Fields(strings.Map(plainRune, raw)), " ")
	if utf8.RuneCountInString(text) <= maxText {
		return text
	}
	// 省略号也算在上限里，命令行再洗一遍时结果不变。
	return string([]rune(text)[:maxText-1]) + "…"
}

// plainRune 换行和制表符先当作空格，其余看不见的字符和坏字节直接去掉。
func plainRune(r rune) rune {
	switch {
	case unicode.IsSpace(r):
		return ' '
	case r == utf8.RuneError, unicode.In(r, unicode.Cc, unicode.Cf):
		return -1
	}
	return r
}
