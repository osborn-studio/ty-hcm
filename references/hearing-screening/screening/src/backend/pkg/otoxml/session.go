// Package otoxml 按 docs/testing/modules/dev-device-file-collect-parse/xml_trans.md 协议解析 OTOsuite .gnd(XML) 检测文件。
// Parse OTOsuite .gnd(XML) measurement files per the XML Data I/F protocol.
//
// 硬约束（R4 真机混版）：解析一律按 local-name 匹配元素，命名空间只用于格式家族识别，
// 禁止假设整树同命名空间（外层 Aud200_12XML、内层 Aud200_11XML 混版为真机常态）。
package otoxml

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"regexp"
	"strconv"

	"golang.org/x/text/encoding/unicode"
	"golang.org/x/text/transform"
)

var xmlNumericCharReferencePattern = regexp.MustCompile(`&#(x[0-9A-Fa-f]+|[0-9]+);`)

// Client .gnd 内患者信息（来源设备电脑 actors.config）
type Client struct {
	ID        string // Actors/Client@Id，现场 SOP 约定为受试者 HS 编号
	LastName  string // 姓
	FirstName string // 名
	BirthDate string // 出生日期原文
	Gender    string // 性别原文（Unknown/Male/Female）
}

// Action .gnd 内单个测量动作
type Action struct {
	DataType    string // ActionId 的 DataType 属性（Audiogram/Impedance_L/Impedance_R 等，真机侧别唯一来源）
	DateTime    string // ActionId 的 DateTime 属性
	Description string // ActionData/Description
	Namespace   string // 格式版本标识：Public 根元素命名空间；根元素无命名空间时回退取首个带命名空间的后代
	RootName    string // Public 根元素局部名（TAudioSession/TAdmittanceSessionNoah 等）
	PublicXML   []byte // Public 内部原始 XML，供强类型抽取二次解析
}

// Session .gnd 文件顶层结构
type Session struct {
	Client  Client   // 患者信息
	Actions []Action // 全部测量动作
}

// xmlSession 命名空间无关映射：encoding/xml 非限定标签按局部名匹配任意命名空间
type xmlSession struct {
	XMLName xml.Name `xml:"Session"`
	Actors  struct {
		Client struct {
			ID        string `xml:"Id,attr"`
			LastName  string `xml:"LastName,attr"`
			FirstName string `xml:"FirstName,attr"`
			BirthDate string `xml:"BirthDate,attr"`
			Gender    string `xml:"Gender,attr"`
		} `xml:"Client"`
	} `xml:"Actors"`
	Actions []struct {
		ActionData struct {
			Description string `xml:"Description"`
			ActionId    struct {
				DataType string `xml:"DataType,attr"`
				DateTime string `xml:"DateTime,attr"`
			} `xml:"ActionId"`
		} `xml:"ActionData"`
		Public struct {
			Inner []byte `xml:",innerxml"`
		} `xml:"Public"`
	} `xml:"Action"`
}

// normalizeEncoding 剥离 UTF-8 BOM；检测 UTF-16 BOM 并转码为 UTF-8（G-5 编码归一）。
func normalizeEncoding(data []byte) []byte {
	// UTF-8 BOM 直接剥离
	if len(data) >= 3 && data[0] == 0xEF && data[1] == 0xBB && data[2] == 0xBF {
		data = data[3:]
	}
	// UTF-16 LE/BE BOM 转码为 UTF-8
	if len(data) >= 2 && ((data[0] == 0xFF && data[1] == 0xFE) || (data[0] == 0xFE && data[1] == 0xFF)) {
		dec := unicode.UTF16(unicode.LittleEndian, unicode.UseBOM).NewDecoder()
		out, _, err := transform.Bytes(dec, data)
		if err == nil {
			data = out
		}
	}
	return stripInvalidXMLCharReferences(data)
}

// stripInvalidXMLCharReferences 清除 OTOsuite Drawings 中 XML 1.0 不允许的数字字符引用。
// 真机文件可能把绘图二进制中的 NUL 序列化为 &#x0;；绘图不是报告字段，丢弃非法字符不影响图像和注释。
func stripInvalidXMLCharReferences(data []byte) []byte {
	return xmlNumericCharReferencePattern.ReplaceAllFunc(data, func(reference []byte) []byte {
		valueText := reference[2 : len(reference)-1]
		base := 10
		if valueText[0] == 'x' {
			base = 16
			valueText = valueText[1:]
		}
		value, err := strconv.ParseUint(string(valueText), base, 32)
		if err != nil || !isValidXML10Character(rune(value)) {
			return nil
		}
		return reference
	})
}

// isValidXML10Character 按 XML 1.0 Fifth Edition 的 Char 范围校验 Unicode 码点。
func isValidXML10Character(value rune) bool {
	return value == 0x9 || value == 0xA || value == 0xD ||
		value >= 0x20 && value <= 0xD7FF ||
		value >= 0xE000 && value <= 0xFFFD ||
		value >= 0x10000 && value <= 0x10FFFF
}

// ParseSession 解析 .gnd 顶层结构，提取患者信息与全部测量 Action（G-1）。
func ParseSession(data []byte) (*Session, error) {
	data = normalizeEncoding(data)
	// 命名空间无关反序列化顶层结构
	var raw xmlSession
	if err := xml.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("解析 Session 失败: %w", err)
	}
	sess := &Session{
		Client: Client{
			ID:        raw.Actors.Client.ID,
			LastName:  raw.Actors.Client.LastName,
			FirstName: raw.Actors.Client.FirstName,
			BirthDate: raw.Actors.Client.BirthDate,
			Gender:    raw.Actors.Client.Gender,
		},
	}
	// 逐 Action 提取元信息与 Public 原始 XML
	for _, a := range raw.Actions {
		act := Action{
			DataType:    a.ActionData.ActionId.DataType,
			DateTime:    a.ActionData.ActionId.DateTime,
			Description: a.ActionData.Description,
			PublicXML:   bytes.TrimSpace(a.Public.Inner),
		}
		// 记录 Public 根元素局部名与命名空间（格式版本标识，G-2）
		if len(act.PublicXML) > 0 {
			act.RootName, act.Namespace = firstElement(act.PublicXML)
		}
		sess.Actions = append(sess.Actions, act)
	}
	return sess, nil
}

// firstElement 返回 XML 片段根元素的局部名与格式命名空间。
// 真机 NOAH 混版容错（R4）：根元素声明 xmlns="" 时（如 TAdmittanceSessionNoah），
// 格式标识下沉在子元素（HIMSA Measurement/Admittance/501），此时回退取首个带命名空间的后代元素，
// 否则 Action.Namespace 为空会导致归类为 unknown 且 TST 映射按 nsPrefix 永远圈不到该 Action。
func firstElement(inner []byte) (local, namespace string) {
	dec := xml.NewDecoder(bytes.NewReader(inner))
	root := true
	for {
		tok, err := dec.Token()
		// 读到片段末尾：返回已识别到的根元素信息（整树无命名空间时 namespace 为空）
		if err != nil {
			return local, namespace
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		// 根元素：命名空间非空即为格式标识，直接返回
		if root {
			local, namespace = se.Name.Local, se.Name.Space
			if namespace != "" {
				return local, namespace
			}
			root = false
			continue
		}
		// 根命名空间为空：首个带命名空间的后代元素即格式标识
		if se.Name.Space != "" {
			return local, se.Name.Space
		}
	}
}

// IsProbablyXML 轻量内容嗅探（BR-08 服务端文件内容校验）：
// 剥离 BOM 后首个非空白字符必须是 '<'，用于上传入口拒绝非 XML 内容。
func IsProbablyXML(data []byte) bool {
	data = normalizeEncoding(data)
	// 跳过前导空白，检查首个有效字符
	for _, b := range data {
		switch b {
		case ' ', '\t', '\r', '\n':
			continue
		default:
			return b == '<'
		}
	}
	return false
}
