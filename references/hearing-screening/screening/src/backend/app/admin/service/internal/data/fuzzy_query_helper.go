package data

import (
	"encoding/json"
	"strings"

	"entgo.io/ent/dialect/sql"
	paginationV1 "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
)

// fuzzyColumn 描述一个需做全模糊匹配的字段：JSON query 键与对应数据库列名的映射。
type fuzzyColumn struct {
	jsonKey string // query JSON 中的键(如 "name"、"code")
	column  string // 数据库列名(如 "name")
}

// applyFuzzyQuery 把 PagingRequest 的 query(JSON 通道)中指定裸键改为「不区分大小写的前后模糊匹配」。
//
// 背景:前端列表页(标签管理/问卷管理等)的「名称」「编码」搜索框直接以裸键
// {"name":"xxx"} 形式提交,go-crud QueryStringConverter 对裸键做 Operator_EQ(精确匹配),
// 导致部分输入 0 结果。本函数把目标字段改为 `ILIKE '%xxx%'`(Postgres 全模糊、大小写不敏感)。
//
// 返回:
//   - selectors: 命中字段的 ILIKE 谓词,调用方拼到查询构造器;
//   - restore  : 恢复 req 原 filtering 状态的回调(保持请求不可变,必须 defer 调用)。
//
// 说明:本函数会把命中字段从 query 裸键剔除并就地改写 req 的 FilteringType oneof
// (剩余键仍交泛型层处理,避免与模糊谓词产生 `name='x' AND name ILIKE '%x%'` 的重复 WHERE);
// filter / filterExpr 通道不干预,原样交泛型按其语义处理。
//
// 安全性(GLOBAL.md 安全底线):
//   - 使用参数化谓词 sql.ContainsFold(底层走占位符绑定,非字符串拼接);
//   - sql.ContainsFold(escapedLikeFold)内部已对 LIKE 通配符 % _ \ 做字面转义并自动包裹 %,防止用户注入额外通配符。
func applyFuzzyQuery(req *paginationV1.PagingRequest, columns []fuzzyColumn) (selectors []func(s *sql.Selector), restore func()) {
	noop := func() {}
	// 仅 query(JSON)通道生效;req==nil、空 columns、filter、filterExpr 通道均不干预
	if req == nil || len(columns) == 0 {
		return nil, noop
	}
	origQuery, isQueryChannel := peekQuery(req)
	if !isQueryChannel {
		return nil, noop
	}
	// 解析 query JSON 并收集命中字段的模糊谓词(同时从 map 剔除裸键)
	raw, fuzzySelectors, touched := parseFuzzySelectors(origQuery, columns)
	if !touched {
		return fuzzySelectors, noop
	}
	// 就地改写 query(剔除后重新序列化,可能为空),并登记 restore 复原(保持请求不可变)
	setQuery(req, remarshalQuery(raw))
	return fuzzySelectors, func() { setQuery(req, origQuery) }
}

// parseFuzzySelectors 解析 query JSON,为命中字段构造 ILIKE 谓词并从 map 剔除该裸键。
// 返回:(剩余 query map, 模糊谓词, 是否命中至少一个字段)。
// 非法 JSON 时 touched=false,交泛型层报错,这里静默不干预。
func parseFuzzySelectors(origQuery string, columns []fuzzyColumn) (raw map[string]any, selectors []func(s *sql.Selector), touched bool) {
	raw = map[string]any{}
	if err := json.Unmarshal([]byte(origQuery), &raw); err != nil {
		return raw, nil, false
	}
	for _, col := range columns {
		keyword, hit := pickFuzzyKeyword(raw, col.jsonKey)
		if !hit {
			continue
		}
		selectors = append(selectors, makeContainsFoldSelector(col.column, keyword))
		delete(raw, col.jsonKey)
		touched = true
	}
	return raw, selectors, touched
}

// peekQuery 读取 PagingRequest 的 query(JSON 通道)值;非 query 通道返回 isQueryChannel=false。
func peekQuery(req *paginationV1.PagingRequest) (query string, isQueryChannel bool) {
	// query 是 oneof filtering_type 的一个分支,按 wrapper 类型断言
	if w, ok := req.FilteringType.(*paginationV1.PagingRequest_Query); ok {
		return w.Query, true
	}
	return "", false
}

// setQuery 覆盖 PagingRequest 的 query(JSON 通道);空串时清空 oneof(走无过滤)。
func setQuery(req *paginationV1.PagingRequest, query string) {
	if strings.TrimSpace(query) == "" {
		// 清空 oneof:不设置任何过滤分支,泛型层视为无过滤条件
		req.FilteringType = nil
		return
	}
	req.FilteringType = &paginationV1.PagingRequest_Query{Query: query}
}

// pickFuzzyKeyword 从已解析的 query map 取出指定键的字符串值(去空白后非空)。
// 仅字符串值参与模糊匹配;非字符串(数值/布尔)返回 hit=false 交由泛型按原语义处理。
func pickFuzzyKeyword(raw map[string]any, key string) (string, bool) {
	val, ok := raw[key]
	if !ok {
		return "", false
	}
	str, ok := val.(string)
	if !ok {
		return "", false
	}
	if strings.TrimSpace(str) == "" {
		return "", false
	}
	return str, true
}

// makeContainsFoldSelector 构造单个「ILIKE '%keyword%'」选择器(闭包内固定列名与关键字)。
//
// 安全说明:sql.ContainsFold(→ escapedLikeFold)内部已对 % _ \ 做字面转义并自动包裹前后 %,
// 故此处传入原始关键字即可(无须调用方再次转义),且底层走参数化占位符(GLOBAL.md 安全底线)。
func makeContainsFoldSelector(column, keyword string) func(s *sql.Selector) {
	return func(s *sql.Selector) {
		s.Where(sql.ContainsFold(column, keyword))
	}
}

// remarshalQuery 把剔除后的 query map 重新序列化为 JSON 字符串;空 map 返回空串。
func remarshalQuery(raw map[string]any) string {
	out, _ := json.Marshal(raw) // map[string]any → JSON 不会失败
	rest := string(out)
	if rest == "{}" {
		rest = ""
	}
	return rest
}
