package otoxml

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// ActionRef 取数来源 Action 引用(排障展示用)。
type ActionRef struct {
	DataType   string // ActionId 的 DataType
	Namespace  string // Public 根元素命名空间
	ActionTime string // Action 的 DateTime 原文
}

// EvalResult 单条目取数结果。
type EvalResult struct {
	Hit          bool       // 是否命中取到值
	Value        string     // 规范化字符串值(数值已换算;枚举已去前缀由调用方比对)
	MatchedPath  string     // 命中路径(排障)
	SourceAction *ActionRef // 取数来源 Action
	Err          string     // 未命中原因/解析错误(中文可读)
}

// miss 构造未命中结果(可读原因)。
func miss(reason string) *EvalResult {
	return &EvalResult{Hit: false, Err: reason}
}

// undefinedSentinel 协议未定义值(G-4:恒视为未测,不回填)。
const undefinedSentinel = float64(undefinedInt)

// Evaluate 对已解析的 Session Actions 按映射逐条取数(纯函数,无副作用)。
// 预览(TST-03)与生产回填(CT-01)共用本实现,保证"预览即生产行为";
// 多 Action/多曲线选择按 T-2 口径:Action 按 DateTime 最新优先,同 Action 内取文档序最后一条匹配。
func Evaluate(actions []Action, mappings map[uint32]*ItemMapping) map[uint32]*EvalResult {
	ev := newEvaluator(actions)
	results := make(map[uint32]*EvalResult, len(mappings))
	// 逐条目取数(缓存使解析每 Action 至多一次)
	for id, m := range mappings {
		if m == nil {
			results[id] = miss("映射未配置,不回填(留待人工)")
			continue
		}
		results[id] = ev.evalOne(m)
	}
	return results
}

// evaluator 单次 Evaluate 的解析缓存(typed/generic 每 Action 至多解析一次)。
type evaluator struct {
	actions []Action       // DateTime 降序(最新优先,T-2)
	typed   map[int]map[string]any
	generic map[int]any
}

// newEvaluator 构造求值器:Action 按 DateTime 字符串降序排序(ISO 时间字典序即时间序)。
func newEvaluator(actions []Action) *evaluator {
	sorted := make([]Action, len(actions))
	copy(sorted, actions)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].DateTime > sorted[j].DateTime })
	return &evaluator{
		actions: sorted,
		typed:   make(map[int]map[string]any),
		generic: make(map[int]any),
	}
}

// typedOf 取第 i 个 Action 的强类型抽取结果(缓存;未命中抽取器/失败返回 nil)。
func (e *evaluator) typedOf(i int) map[string]any {
	if v, ok := e.typed[i]; ok {
		return v
	}
	_, t := ExtractTyped(e.actions[i])
	e.typed[i] = t
	return t
}

// genericOf 取第 i 个 Action 的通用结构树(缓存;解析失败返回 nil)。
func (e *evaluator) genericOf(i int) any {
	if v, ok := e.generic[i]; ok {
		return v
	}
	tree, err := ToGenericJSON(e.actions[i].PublicXML)
	if err != nil {
		tree = nil
	}
	e.generic[i] = tree
	return tree
}

// actionRef 构造来源引用。
func (e *evaluator) actionRef(i int) *ActionRef {
	a := e.actions[i]
	return &ActionRef{DataType: a.DataType, Namespace: a.Namespace, ActionTime: a.DateTime}
}

// nsAliases 命名空间别名：主 nsPrefix 未命中时按别名再尝试一轮。
// 真机 NOAH 导抗命名空间含 "admittance"，与条目映射 nsPrefix "impedance100" 不同，
// 但两者同属 impedance 类（Categorize 已正确归类），抽取器输出键归一（CT-03），
// 故在匹配层增加别名使同一套 IMP_* 映射跨格式取数。
// 扩展方式：新增 key-value 即可（如未来 REM/Hit 有类似跨命名空间需求）。
var nsAliases = map[string][]string{
	"impedance100": {"admittance"},
}

// evalOne 单映射取数:按命名空间前缀圈定 Action 后按 source 分发。
// 主 nsPrefix 全部 miss 时按 nsAliases 别名回退再尝试一轮，命中后行为与主匹配一致。
func (e *evaluator) evalOne(m *ItemMapping) *EvalResult {
	// 第一轮：主 nsPrefix 匹配
	if r := e.evalOneWithPrefix(m, strings.ToLower(m.NsPrefix)); r != nil {
		return r
	}
	// 第二轮：别名回退（仅主 nsPrefix 全部 miss 时才走）
	for _, alias := range nsAliases[m.NsPrefix] {
		if r := e.evalOneWithPrefix(m, strings.ToLower(alias)); r != nil {
			return r
		}
	}
	return miss(fmt.Sprintf("文件内无命名空间前缀 %s 的测量Action", m.NsPrefix))
}

// evalOneWithPrefix 用给定前缀遍历 Actions 尝试匹配取数。
// 命中返回结果；全部 miss 返回 nil（由调用方决定是否继续尝试别名）。
func (e *evaluator) evalOneWithPrefix(m *ItemMapping, prefix string) *EvalResult {
	var lastMiss *EvalResult
	for i := range e.actions {
		if !strings.Contains(strings.ToLower(e.actions[i].Namespace), prefix) {
			continue
		}
		// 按 source 分发;单 Action 未命中继续尝试更早的 Action(保留具体原因)
		var r *EvalResult
		switch m.Source {
		case SourceTyped:
			r = e.evalTyped(i, m.Typed)
		case SourceGeneric:
			r = e.evalGeneric(i, m.Generic, true)
		case SourceRaw:
			r = e.evalRaw(i, m.Generic)
		default:
			return miss("映射source非法")
		}
		if r.Hit {
			return r
		}
		lastMiss = r
		// RAW 未配路径属于确定性未命中,不再尝试其他 Action
		if m.Source == SourceRaw && m.Generic == nil {
			return r
		}
	}
	// 有匹配到 Action 但取数 miss → 返回最后一条 miss 原因（带 prefix 信息供排障）
	if lastMiss != nil {
		return lastMiss
	}
	// 完全无匹配 Action → 返回 nil 让调用方继续尝试别名
	return nil
}

// evalTyped 强类型取数:metric 条目集 → 侧别/传导过滤 → 取值键。
func (e *evaluator) evalTyped(i int, t *TypedRule) *EvalResult {
	typed := e.typedOf(i)
	if typed == nil {
		return miss("该Action无强类型抽取结果(降级通用结构)")
	}
	entries, ok := typed[t.Metric].([]map[string]any)
	if !ok || len(entries) == 0 {
		return miss(fmt.Sprintf("强类型指标 %s 无数据", t.Metric))
	}
	// 侧别/传导过滤后取文档序最后一条匹配(T-2 同 Action 内后测优先)
	var pick map[string]any
	for _, entry := range entries {
		if !typedEntryMatches(entry, t) {
			continue
		}
		pick = entry
	}
	if pick == nil {
		return miss("无匹配侧别/传导方式的测量曲线(或侧别键待CT-03扩展)")
	}
	// toneThr:进入点集按频点取阈值
	if t.Metric == "toneThr" {
		return e.pickTonePoint(i, pick, t)
	}
	// 其余指标:直接按取值键取值
	v, ok := pick[t.ValueKey]
	if !ok || v == nil {
		return miss(fmt.Sprintf("取值键 %s 缺失(设备未输出或扩展未上线)", t.ValueKey))
	}
	return &EvalResult{
		Hit: true, Value: formatEvalValue(v),
		MatchedPath:  fmt.Sprintf("typed:%s[side=%s].%s", t.Metric, t.Side, t.ValueKey),
		SourceAction: e.actionRef(i),
	}
}

// typedEntryMatches 侧别与传导过滤(side 缺省=不过滤;toneThr 恒限气导族,T-1)。
func typedEntryMatches(entry map[string]any, t *TypedRule) bool {
	// 侧别过滤(要求侧别但条目无 side 键 → 不匹配)
	if t.Side != "" {
		side, _ := entry["side"].(string)
		if side != t.Side {
			return false
		}
	}
	// 听阈恒限气导族(骨导/声场不回填字段基线,T-1)
	if t.Metric == "toneThr" {
		conduction, _ := entry["conduction"].(string)
		want := t.Conduction
		if want == "" {
			want = "air"
		}
		if conduction != want {
			return false
		}
	}
	return true
}

// pickTonePoint 听阈曲线内按频点取阈值(dB10 换算已在抽取器完成)。
func (e *evaluator) pickTonePoint(i int, curve map[string]any, t *TypedRule) *EvalResult {
	points, _ := curve["points"].([]map[string]any)
	for _, p := range points {
		freq, _ := p["freqHz"].(int)
		if freq != t.Selector.FreqHz {
			continue
		}
		v, ok := p["thresholdDb"]
		if !ok || v == nil {
			continue
		}
		return &EvalResult{
			Hit: true, Value: formatEvalValue(v),
			MatchedPath:  fmt.Sprintf("typed:toneThr[side=%s,freqHz=%d].thresholdDb", t.Side, t.Selector.FreqHz),
			SourceAction: e.actionRef(i),
		}
	}
	return miss(fmt.Sprintf("曲线内无 %dHz 频点(或该点未测)", t.Selector.FreqHz))
}

// pathNode 路径行走中的候选节点(携带路径上的祖先链,供祖先过滤)。
type pathNode struct {
	node  any
	chain []any // 从根到父节点的路径节点(均为 map)
}

// evalGeneric 通用结构取数:local-name 路径 → 祖先/节点过滤 → 属性/文本 → 换算。
func (e *evaluator) evalGeneric(i int, g *GenericRule, applyTransform bool) *EvalResult {
	tree := e.genericOf(i)
	if tree == nil {
		return miss("该Action通用结构解析失败")
	}
	// 路径行走(local-name 逐段,命名空间宽容,G-2)
	candidates := walkGenericPath(tree, strings.Split(g.Path, "/"))
	// 过滤后取文档序最后一条匹配
	var pick *pathNode
	for idx := range candidates {
		if !genericNodeMatches(&candidates[idx], g) {
			continue
		}
		pick = &candidates[idx]
	}
	if pick == nil {
		return miss("通用路径未命中(路径/过滤器无匹配节点)")
	}
	// 取值:属性优先,否则元素文本
	rawVal, ok := genericNodeValue(pick.node, g.Attr)
	if !ok {
		return miss(fmt.Sprintf("命中节点缺少属性/文本 %s", g.Attr))
	}
	// 换算与未定义值过滤(G-4)
	value, err := applyGenericTransform(rawVal, g.Transform, applyTransform)
	if err != nil {
		return miss(err.Error())
	}
	return &EvalResult{
		Hit: true, Value: value,
		MatchedPath:  fmt.Sprintf("generic:%s@%s", g.Path, g.Attr),
		SourceAction: e.actionRef(i),
	}
}

// evalRaw RAW 透传:未配路径不回填;配了路径按原始字符串透传(transform 恒 NONE)。
func (e *evaluator) evalRaw(i int, g *GenericRule) *EvalResult {
	if g == nil {
		return miss("RAW未配置取数路径,不回填(留待人工/待D-03确认)")
	}
	return e.evalGeneric(i, g, false)
}

// walkGenericPath 按 local-name 路径段收集候选节点(重复元素展开,携带祖先链)。
func walkGenericPath(root any, segs []string) []pathNode {
	level := []pathNode{{node: root}}
	for _, seg := range segs {
		var next []pathNode
		for _, pn := range level {
			m, ok := pn.node.(map[string]any)
			if !ok {
				continue
			}
			// 子链 = 祖先链 + 当前节点
			chain := append(append([]any{}, pn.chain...), pn.node)
			for _, child := range childrenByName(m, seg) {
				next = append(next, pathNode{node: child, chain: chain})
			}
		}
		level = next
	}
	return level
}

// childrenByName 取通用结构节点的同名子节点列表(单值/数组归一)。
func childrenByName(m map[string]any, name string) []any {
	v, ok := m[name]
	if !ok {
		return nil
	}
	if arr, isArr := v.([]any); isArr {
		return arr
	}
	return []any{v}
}

// genericNodeMatches 目标节点过滤 + 祖先过滤(每个祖先过滤器须被链上任一祖先满足)。
func genericNodeMatches(pn *pathNode, g *GenericRule) bool {
	// 目标节点属性过滤(AND)
	for _, f := range g.NodeFilters {
		if !attrMatches(pn.node, f.Attr, f.Eq, f.EnumIn) {
			return false
		}
	}
	// 祖先过滤:relPath 从链上任一祖先解析,任一命中即满足该过滤器
	for _, f := range g.AncestorFilters {
		if !ancestorMatches(pn.chain, f) {
			return false
		}
	}
	return true
}

// ancestorMatches 链上任一祖先经 relPath 解析后属性命中即满足。
func ancestorMatches(chain []any, f AncestorFilter) bool {
	segs := strings.Split(f.RelPath, "/")
	for _, anc := range chain {
		// 从该祖先向下解析 relPath
		for _, pn := range walkGenericPath(anc, segs) {
			if attrMatches(pn.node, f.Attr, f.Eq, f.EnumIn) {
				return true
			}
		}
	}
	return false
}

// attrMatches 节点属性比对:eq 精确;enumIn 去枚举前缀后比对(G-7,双向容错)。
func attrMatches(node any, attr, eq string, enumIn []string) bool {
	m, ok := node.(map[string]any)
	if !ok {
		return false
	}
	val, _ := m["@"+attr].(string)
	if val == "" {
		return false
	}
	if eq != "" {
		return val == eq
	}
	// 枚举族匹配:两侧均去前缀比对(4.80 裸值与 4.92 带前缀双形态兼容)
	stripped := stripEnumPrefix(val)
	for _, want := range enumIn {
		if strings.EqualFold(stripped, stripEnumPrefix(want)) {
			return true
		}
	}
	return false
}

// genericNodeValue 取节点值:attr 非空取属性;否则纯文本节点取自身/元素取 #text。
func genericNodeValue(node any, attr string) (string, bool) {
	if attr != "" {
		m, ok := node.(map[string]any)
		if !ok {
			return "", false
		}
		v, ok := m["@"+attr].(string)
		return v, ok
	}
	// 无属性:纯文本元素直接为字符串
	if s, ok := node.(string); ok {
		return s, true
	}
	if m, ok := node.(map[string]any); ok {
		if s, ok := m["#text"].(string); ok {
			return s, true
		}
	}
	return "", false
}

// applyGenericTransform 单位换算与未定义值过滤(G-4:-32767 恒视为未测)。
// applyTransform=false(RAW)仅做未定义值过滤,原始字符串透传。
func applyGenericTransform(raw, transform string, applyTransform bool) (string, error) {
	// 未定义值过滤(数值形态时)
	if f, err := strconv.ParseFloat(strings.TrimSpace(raw), 64); err == nil && f == undefinedSentinel {
		return "", fmt.Errorf("设备未测(-32767)")
	}
	if !applyTransform || transform == TransformNone || transform == "" {
		return raw, nil
	}
	// 数值换算
	f, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil {
		return "", fmt.Errorf("取值 %q 非数值,无法按 %s 换算", raw, transform)
	}
	switch transform {
	case TransformDB10, TransformDG3600:
		f = f / 10.0
	case TransformPCT100:
		f = f / 10000.0
	}
	return strconv.FormatFloat(f, 'f', -1, 64), nil
}

// formatEvalValue 强类型值规范化为字符串(浮点去尾零;其余 fmt 缺省)。
func formatEvalValue(v any) string {
	switch x := v.(type) {
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case string:
		return x
	case int:
		return strconv.Itoa(x)
	default:
		return fmt.Sprintf("%v", x)
	}
}
