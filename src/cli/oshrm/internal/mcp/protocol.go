// Package mcp 让 AI 工具通过标准输入输出查询 HRM。只有四个只读工具，不监听网络端口。
//
// 协议依据官方规范：新一代 2026-07-28（不握手，每个请求自带版本），旧一代 2025-11-25 及更早（先握手）。
package mcp

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"slices"
)

// 两代协议的版本。
const (
	modernVersion = "2026-07-28" // 新一代
	batchVersion  = "2025-03-26" // 只有这一版允许一次发多条
)

// legacyVersions 支持的旧版本，最新的在最前面。
var legacyVersions = []string{"2025-11-25", "2025-06-18", batchVersion, "2024-11-05"}

// allVersions 支持的全部版本，按规范的例子新旧都列。
var allVersions = append([]string{modernVersion}, legacyVersions...)

// 请求说明里的固定名称。
const (
	versionKey    = "io.modelcontextprotocol/protocolVersion"    // 协议版本
	abilityKey    = "io.modelcontextprotocol/clientCapabilities" // 对方的能力
	serverInfoKey = "io.modelcontextprotocol/serverInfo"         // 本程序的名字和版本
)

// 协议规定的错误码。
const (
	codeParse       = -32700 // 不是 JSON
	codeRequest     = -32600 // 不是合格的请求
	codeMethod      = -32601 // 没有这个方法
	codeParams      = -32602 // 参数不对
	codeUnsupported = -32022 // 不支持这个协议版本
)

// lineLimit 一行最多多少字节，正常请求远小于这个数。
const lineLimit = 1 << 20

// message 对方发来的一条消息。
type message struct {
	JSONRPC string          `json:"jsonrpc"` // 固定为 2.0
	ID      json.RawMessage `json:"id"`      // 请求编号，通知没有
	Method  string          `json:"method"`  // 方法，对方的回答没有
	Params  json.RawMessage `json:"params"`  // 参数
	Result  json.RawMessage `json:"result"`  // 对方的回答
	Error   json.RawMessage `json:"error"`   // 对方的报错
}

// response 本程序的一条回答。
type response struct {
	JSONRPC string          `json:"jsonrpc"`          // 固定为 2.0
	ID      json.RawMessage `json:"id,omitempty"`     // 对应的请求编号，读不出时不写
	Result  any             `json:"result,omitempty"` // 结果
	Error   *fault          `json:"error,omitempty"`  // 协议错误
}

// fault 协议错误。查询失败不走这里，而是放在工具结果里，让 AI 看得到原因。
type fault struct {
	Code    int    `json:"code"`           // 错误码
	Message string `json:"message"`        // 说明
	Data    any    `json:"data,omitempty"` // 附带内容
}

// failed 组装一条协议错误。
func failed(id json.RawMessage, code int, text string) response {
	return response{JSONRPC: "2.0", ID: id, Error: &fault{Code: code, Message: text}}
}

// parse 读出一条消息，不合格时返回要回答的错误。
func parse(raw []byte) (message, *response) {
	var m message
	if !json.Valid(raw) {
		bad := failed(nil, codeParse, "不是完整的 JSON")
		return m, &bad
	}
	err := json.Unmarshal(raw, &m)
	// 编号只能是文字或数字，不合格时不照抄回去。
	good := m.ID == nil || bytes.ContainsAny(m.ID[:1], `"-0123456789`)
	if err != nil || !good {
		bad := failed(nil, codeRequest, "不是合格的请求")
		return m, &bad
	}
	if m.JSONRPC != "2.0" || m.Method == "" && m.Result == nil && m.Error == nil {
		bad := failed(m.ID, codeRequest, "不是合格的请求")
		return m, &bad
	}
	return m, nil
}

// readLine 读一行。过长时丢掉整行并说明，不占用更多内存。
func readLine(in *bufio.Reader) (line []byte, long bool, err error) {
	line, err = in.ReadSlice('\n')
	for errors.Is(err, bufio.ErrBufferFull) {
		long = true
		_, err = in.ReadSlice('\n')
	}
	return bytes.TrimSpace(line), long, err
}

// meta 读出请求里的版本说明，没有参数时返回空。
func (m message) meta() (map[string]json.RawMessage, error) {
	var p struct {
		Meta map[string]json.RawMessage `json:"_meta"` // 每个请求自带的说明
	}
	if m.Params == nil {
		return nil, nil
	}
	err := json.Unmarshal(m.Params, &p)
	return p.Meta, err
}

// era 判断按哪一版协议回答。自带版本的按新一代处理，其余看有没有握过手。
func era(m message, agreed string) (string, *fault) {
	meta, err := m.meta()
	if err != nil {
		return "", &fault{Code: codeParams, Message: "参数的写法不对"}
	}
	if raw, ok := meta[versionKey]; ok {
		return modernVersion, checkModern(raw, meta[abilityKey])
	}
	// 握手和探活可以在握手之前发。
	if agreed == "" && m.Method != "initialize" && m.Method != "ping" {
		return "", &fault{Code: codeParams, Message: "请先握手，或在每个请求里写明协议版本"}
	}
	return agreed, nil
}

// checkModern 核对新一代请求自带的说明。
func checkModern(version, abilities json.RawMessage) *fault {
	var asked string
	if json.Unmarshal(version, &asked) != nil || asked != modernVersion {
		return &fault{Code: codeUnsupported, Message: "不支持这个协议版本", Data: map[string]any{"supported": allVersions, "requested": asked}}
	}
	// 新一代规定必须写明对方的能力。
	var ability map[string]any
	if json.Unmarshal(abilities, &ability) != nil || ability == nil {
		return &fault{Code: codeParams, Message: "缺少 " + abilityKey}
	}
	return nil
}

// agree 旧一代握手：认识对方的版本就照用，不认识就给出最新的旧版本。
func agree(m message) string {
	var p struct {
		Version string `json:"protocolVersion"` // 对方想用的版本
	}
	if json.Unmarshal(m.Params, &p) == nil && slices.Contains(legacyVersions, p.Version) {
		return p.Version
	}
	return legacyVersions[0]
}
