package reply

import (
	"encoding/json"
	"strings"
	"unicode"
)

// textLimit 一项业务文字最多保留多少个字。
const textLimit = 200

// Text 来自服务器的文字，解析时就清洗，后面不用再处理。
type Text string

// UnmarshalJSON 解析并清洗，空值当作空文字。
func (t *Text) UnmarshalJSON(raw []byte) error {
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return err
	}
	*t = Text(Clean(s))
	return nil
}

// Clean 去掉控制字符和看不见的格式字符，换行变空格，过长截断。文字的意思不改。
func Clean(s string) string {
	s = strings.Map(func(r rune) rune {
		// 换行、制表等空白统一成空格。
		if unicode.IsSpace(r) {
			return ' '
		}
		// 终端转义、零宽字符和改变文字方向的字符都去掉。
		if unicode.In(r, unicode.Cc, unicode.Cf) {
			return -1
		}
		return r
	}, s)
	runes := []rune(strings.Join(strings.Fields(s), " "))
	if len(runes) > textLimit {
		return string(runes[:textLimit]) + "…"
	}
	return string(runes)
}
