package otoxml

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"strings"
)

// ToGenericJSON 将任意 XML 元素转为通用 JSON 结构（G-3 无损结构化）：
// 属性 → "@名"，文本 → "#text"（纯文本元素直接为字符串），重复子元素 → 数组。
// 该结构覆盖 xml_trans.md 全部格式的无损结构化落库。
func ToGenericJSON(xmlData []byte) (any, error) {
	dec := xml.NewDecoder(bytes.NewReader(normalizeEncoding(xmlData)))
	// 定位首个元素作为根
	for {
		tok, err := dec.Token()
		if err != nil {
			return nil, fmt.Errorf("XML 无有效根元素: %w", err)
		}
		if se, ok := tok.(xml.StartElement); ok {
			return buildElement(dec, se)
		}
	}
}

// buildElement 递归构建单个元素的通用 JSON 结构
func buildElement(dec *xml.Decoder, start xml.StartElement) (any, error) {
	node := map[string]any{}
	// 属性 → "@名"
	for _, a := range start.Attr {
		// 剔除 xmlns 声明，命名空间已在 Action.Namespace 单独记录
		if a.Name.Space == "xmlns" || a.Name.Local == "xmlns" {
			continue
		}
		node["@"+a.Name.Local] = a.Value
	}
	var text strings.Builder
	// 消费子节点直到当前元素闭合
	for {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			// 子元素递归构建并按局部名归并
			child, err := buildElement(dec, t)
			if err != nil {
				return nil, err
			}
			appendChild(node, t.Name.Local, child)
		case xml.CharData:
			text.Write(t)
		case xml.EndElement:
			// 元素闭合：纯文本元素退化为字符串，否则文本落 "#text"
			s := strings.TrimSpace(text.String())
			if len(node) == 0 {
				return s, nil // 纯文本元素
			}
			if s != "" {
				node["#text"] = s
			}
			return node, nil
		}
	}
}

// appendChild 同名子元素第二次出现时合并为数组
func appendChild(node map[string]any, name string, child any) {
	existing, ok := node[name]
	if !ok {
		node[name] = child
		return
	}
	// 已是数组则追加，否则升格为数组
	if arr, isArr := existing.([]any); isArr {
		node[name] = append(arr, child)
		return
	}
	node[name] = []any{existing, child}
}
