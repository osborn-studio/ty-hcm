package otoxml

import (
	"strconv"
	"strings"
	"unicode/utf16"

	"golang.org/x/text/encoding/charmap"
)

// rtfGroupState 保存可继承的 RTF 分组状态。
type rtfGroupState struct {
	ucSkip          int  // ucSkip 是 Unicode 控制字后的回退字符数。
	skipDestination bool // skipDestination 表示当前分组不输出正文。
}

// rtfTextParser 是面向设备评语的容错 RTF 文本解析器。
type rtfTextParser struct {
	source        []byte          // source 是待解析的 RTF 字节。
	position      int             // position 是当前读取位置。
	state         rtfGroupState   // state 是当前分组状态。
	stack         []rtfGroupState // stack 保存父分组状态。
	fallbackLeft  int             // fallbackLeft 是仍需跳过的 ANSI 回退字符数。
	highSurrogate uint16          // highSurrogate 保存待配对的 UTF-16 高代理项。
	output        strings.Builder // output 收集已解码正文。
}

// ExtractRTFText 将纯文本或 RTF 设备评语归一为业务文本。
func ExtractRTFText(value string) string {
	trimmed := strings.TrimSpace(value)
	if !strings.HasPrefix(strings.ToLower(trimmed), `{\rtf`) {
		return normalizeReportComment(trimmed)
	}
	parser := &rtfTextParser{source: []byte(trimmed), state: rtfGroupState{ucSkip: 1}}
	return normalizeReportComment(parser.parse())
}

// parse 扫描完整 RTF；损坏尾部按已成功解析的正文降级返回。
func (p *rtfTextParser) parse() string {
	for p.position < len(p.source) {
		current := p.source[p.position]
		p.position++
		// 分组、控制字与普通字符分别处理。
		switch current {
		case '{':
			p.pushGroup()
		case '}':
			p.popGroup()
		case '\\':
			p.parseEscape()
		default:
			p.writeByte(current)
		}
	}
	p.flushHighSurrogate()
	return p.output.String()
}

// pushGroup 继承当前分组状态。
func (p *rtfTextParser) pushGroup() {
	p.stack = append(p.stack, p.state)
}

// popGroup 恢复父分组状态。
func (p *rtfTextParser) popGroup() {
	if len(p.stack) == 0 {
		return
	}
	p.state = p.stack[len(p.stack)-1]
	p.stack = p.stack[:len(p.stack)-1]
}

// parseEscape 解析转义符号、十六进制字符或控制字。
func (p *rtfTextParser) parseEscape() {
	if p.position >= len(p.source) {
		return
	}
	current := p.source[p.position]
	p.position++
	// 非字母控制符直接按符号规则处理。
	if !isASCIILetter(current) {
		p.parseControlSymbol(current)
		return
	}
	word, parameter, hasParameter := p.readControlWord(current)
	p.applyControlWord(word, parameter, hasParameter)
}

// parseControlSymbol 处理 RTF 单字符控制符。
func (p *rtfTextParser) parseControlSymbol(symbol byte) {
	switch symbol {
	case '\\', '{', '}':
		p.writeByte(symbol)
	case '\'':
		p.writeHexByte()
	case '*':
		p.state.skipDestination = true
	case '~':
		p.writeRune('\u00a0')
	case '_':
		p.writeRune('\u2011')
	}
}

// readControlWord 读取控制字以及可选的有符号整数参数。
func (p *rtfTextParser) readControlWord(first byte) (string, int, bool) {
	start := p.position - 1
	for p.position < len(p.source) && isASCIILetter(p.source[p.position]) {
		p.position++
	}
	word := strings.ToLower(string(p.source[start:p.position]))
	parameter, hasParameter := p.readControlParameter()
	// 空格只是控制字分隔符，不属于正文。
	if p.position < len(p.source) && p.source[p.position] == ' ' {
		p.position++
	}
	return word, parameter, hasParameter
}

// readControlParameter 读取控制字后的有符号十进制参数。
func (p *rtfTextParser) readControlParameter() (int, bool) {
	start := p.position
	if p.position < len(p.source) && (p.source[p.position] == '-' || p.source[p.position] == '+') {
		p.position++
	}
	digitStart := p.position
	for p.position < len(p.source) && isASCIIDigit(p.source[p.position]) {
		p.position++
	}
	if digitStart == p.position {
		p.position = start
		return 0, false
	}
	value, err := strconv.Atoi(string(p.source[start:p.position]))
	return value, err == nil
}

// applyControlWord 应用正文相关控制字并忽略格式控制字。
func (p *rtfTextParser) applyControlWord(word string, parameter int, hasParameter bool) {
	if isRTFDestination(word) {
		p.state.skipDestination = true
		return
	}
	// 被忽略分组中的控制字只维护分组结构。
	if p.state.skipDestination {
		return
	}
	switch word {
	case "uc":
		p.applyUCSkip(parameter, hasParameter)
	case "u":
		p.applyUnicode(parameter, hasParameter)
	case "line", "par":
		p.writeRune('\n')
	case "tab":
		p.writeRune('\t')
	case "emdash":
		p.writeRune('\u2014')
	case "endash":
		p.writeRune('\u2013')
	}
}

// applyUCSkip 更新 Unicode 字符后的 ANSI 回退长度。
func (p *rtfTextParser) applyUCSkip(parameter int, hasParameter bool) {
	if !hasParameter || parameter < 0 {
		return
	}
	p.state.ucSkip = parameter
}

// applyUnicode 写入有符号 UTF-16 code unit 并安排回退字符跳过。
func (p *rtfTextParser) applyUnicode(parameter int, hasParameter bool) {
	if !hasParameter {
		return
	}
	p.writeUTF16Unit(uint16(int16(parameter)))
	p.fallbackLeft = p.state.ucSkip
}

// writeUTF16Unit 合并代理对并写入 Unicode 字符。
func (p *rtfTextParser) writeUTF16Unit(unit uint16) {
	if utf16.IsSurrogate(rune(unit)) {
		p.writeSurrogate(unit)
		return
	}
	p.flushHighSurrogate()
	p.output.WriteRune(rune(unit))
}

// writeSurrogate 缓存高代理项或与低代理项配对。
func (p *rtfTextParser) writeSurrogate(unit uint16) {
	if 0xD800 <= unit && unit <= 0xDBFF {
		p.flushHighSurrogate()
		p.highSurrogate = unit
		return
	}
	if p.highSurrogate != 0 {
		p.output.WriteRune(utf16.DecodeRune(rune(p.highSurrogate), rune(unit)))
		p.highSurrogate = 0
		return
	}
	p.output.WriteRune('\uFFFD')
}

// flushHighSurrogate 将未配对代理项降级为替换字符。
func (p *rtfTextParser) flushHighSurrogate() {
	if p.highSurrogate == 0 {
		return
	}
	p.output.WriteRune('\uFFFD')
	p.highSurrogate = 0
}

// writeHexByte 解码 \'hh 形式的 Windows-1252 字符。
func (p *rtfTextParser) writeHexByte() {
	if p.position+2 > len(p.source) {
		p.position = len(p.source)
		return
	}
	value, err := strconv.ParseUint(string(p.source[p.position:p.position+2]), 16, 8)
	p.position += 2
	if err != nil || p.consumeFallback() || p.state.skipDestination {
		return
	}
	decoded, err := charmap.Windows1252.NewDecoder().Bytes([]byte{byte(value)})
	if err == nil {
		p.output.Write(decoded)
	}
}

// writeByte 写入普通 ASCII/UTF-8 字节。
func (p *rtfTextParser) writeByte(value byte) {
	if p.consumeFallback() || p.state.skipDestination {
		return
	}
	p.output.WriteByte(value)
}

// writeRune 写入控制字生成的字符。
func (p *rtfTextParser) writeRune(value rune) {
	if p.consumeFallback() || p.state.skipDestination {
		return
	}
	p.flushHighSurrogate()
	p.output.WriteRune(value)
}

// consumeFallback 消耗一个 Unicode 回退字符配额。
func (p *rtfTextParser) consumeFallback() bool {
	if p.fallbackLeft <= 0 {
		return false
	}
	p.fallbackLeft--
	return true
}

// isRTFDestination 判断不应进入正文的结构化分组。
func isRTFDestination(word string) bool {
	switch word {
	case "fonttbl", "colortbl", "stylesheet", "info", "pict", "object",
		"header", "footer", "footnote", "fldinst", "datafield":
		return true
	default:
		return false
	}
}

// normalizeReportComment 去除设备包装标记并规范空白行。
func normalizeReportComment(value string) string {
	value = strings.ReplaceAll(value, "\r\n", "\n")
	value = strings.ReplaceAll(value, "\r", "\n")
	value = strings.ReplaceAll(value, "[Cam]", "")
	value = strings.ReplaceAll(value, "[/Cam]", "")
	lines := strings.Split(value, "\n")
	cleaned := make([]string, 0, len(lines))
	for _, line := range lines {
		// 空行只保留在有效正文段落之间。
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			cleaned = append(cleaned, trimmed)
		}
	}
	return strings.TrimSpace(strings.Join(cleaned, "\n"))
}

// isASCIILetter 判断字节是否为控制字字母。
func isASCIILetter(value byte) bool {
	return value >= 'A' && value <= 'Z' || value >= 'a' && value <= 'z'
}

// isASCIIDigit 判断字节是否为十进制数字。
func isASCIIDigit(value byte) bool {
	return value >= '0' && value <= '9'
}
