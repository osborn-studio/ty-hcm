// 以真实名册备注流程产出脱敏交接原件，并逐项比对交接文档中的模板。
package server_test

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

// perExampleDoc 从包目录向上相对定位交接文档，只读不写。
const perExampleDoc = "../../../../../../../docs/endpoints/modules/PER-api-and-sequence.md"

// perExampleRequestMark 请求模板在交接文档中独占一行的标记。
const perExampleRequestMark = "<!-- PER-NOTE-REQUEST -->"

// perExampleReplyMark 回执节选在交接文档中独占一行的标记。
const perExampleReplyMark = "<!-- PER-NOTE-REPLY -->"

// perExampleWords 交接文档必须逐项写明、由前端和下游自行复验的事项。
var perExampleWords = []string{"重新登录", "权限变化", "按月下载", "来源引用", "请求号", "修订", "字段掩码", "恢复"}

// TestPERContractExample 先走通真实备注流程，再用实测脱敏模板逐项比对交接文档。
func TestPERContractExample(t *testing.T) {
	a, spec := liveRoster(t)
	in := noteInput(t, a, spec["arrivalDate"])
	row := perExampleSave(t, a, in)
	// 旧快照失效、重新登录和数据库回读都属于真实流程。
	a.reader.call(t, rosterPath+"detail", in["target"].(object), 409)
	readNoteAfterRestart(t, a, spec)
	// 原件只含规范化模板和已断言的两个字段，先于文档检查输出。
	req, rep := perExampleRequest(t, "请求", in), perExampleReply(row)
	perExampleLog(t, perExampleRequestMark, req)
	perExampleLog(t, perExampleReplyMark, rep)
	perExampleCompare(t, perExampleRead(t), req, rep)
}

// TestPERContractHandoff 交接文档须逐项写明前端和下游必须自行复验的八项事项。
func TestPERContractHandoff(t *testing.T) {
	raw := perExampleRead(t)
	// 每个关键字独立成子用例，缺失时只报条目名称。
	for _, word := range perExampleWords {
		t.Run(word, func(t *testing.T) {
			if !strings.Contains(raw, word) {
				t.Fatal("交接文档缺少该关键字")
			}
		})
	}
}

// perExampleSave 真实提交详情与备注，核对受限身份的实际回显且不含卡号。
func perExampleSave(t *testing.T, a *approvalEnv, in object) object {
	t.Helper()
	target := in["target"].(object)
	// 行键只在同一获权详情内可用，备注沿该目标提交。
	a.reader.call(t, rosterPath+"detail", target, 200)
	row := a.reader.call(t, rosterPath+"note", in, 200)
	// 无权姓名整项缺席，备注原样保存，工作备注从未填写推进到首版。
	if row["name"] != nil || row["note"] != "交接确认" || in["expectedVersion"] != "0" || row["version"] != "1" {
		t.Fatal("备注回执与受限身份回显不符")
	}
	// 卡尾是唯一的卡号字段，回执连字段都不应出现。
	if row["cardTail"] != nil {
		t.Fatal("备注回执不应包含卡号")
	}
	return row
}

// perExampleRequest 递归复制真实请求：容器继续下钻，其余字段交给白名单判定。
func perExampleRequest(t *testing.T, path string, in object) object {
	t.Helper()
	out := object{}
	// 逐字段处理，任何真实动态值都不会进入原件。
	for name, value := range in {
		if nested, ok := value.(object); ok {
			out[name] = perExampleRequest(t, path+"."+name, nested)
			continue
		}
		out[name] = perExampleField(t, path+"."+name, name, value)
	}
	return out
}

// perExampleField 四个动态字段换成同名尖括号占位符，固定字符串原样保留，其余判红。
func perExampleField(t *testing.T, path, name string, value any) any {
	t.Helper()
	switch name {
	// 随运行变化的字段不得以真实值出现。
	case "day", "snapshot", "key", "requestId":
		return "<" + name + ">"
	// 固定字段原样保留，版本仍是真实字符串。
	case "expectedVersion", "updateMask", "note":
		if text, ok := value.(string); ok {
			return text
		}
	}
	// 未登记或类型不符只报路径，不报取值。
	t.Fatalf("规范化请求出现未登记字段 %s", path)
	return nil
}

// perExampleReply 回执只节选已断言的两个字段，不携带行键或其他业务信息。
func perExampleReply(row object) object {
	return object{"note": row["note"], "version": row["version"]}
}

// perExampleLog 按交接文档约定格式输出一个实测模板，内容均已确认可公开。
func perExampleLog(t *testing.T, mark string, value any) {
	t.Helper()
	// 与文档的标记和围栏保持一致，便于从日志直接摘录。
	t.Log(mark + "\n```json\n" + perExampleJSON(t, value) + "\n```")
}

// perExampleJSON 以两空格缩进的多行 JSON 输出，占位符的尖括号保持原样。
func perExampleJSON(t *testing.T, value any) string {
	t.Helper()
	var buf bytes.Buffer
	// 关闭 HTML 转义，尖括号占位符才不会变成 \u003c 形态。
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	ensure(t, enc.Encode(value))
	return strings.TrimSuffix(buf.String(), "\n")
}

// perExampleRead 只读方式载入交接文档，缺失按验收失败处理而不跳过。
func perExampleRead(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(perExampleDoc)
	// 文档尚未交付属于业务验收失败，不能当作环境问题跳过。
	if err != nil {
		t.Fatalf("读取交接文档 %s 失败：%v", perExampleDoc, err)
	}
	return string(raw)
}

// perExampleCompare 请求模板逐字段、回执节选三字段都必须与实测原件一致。
func perExampleCompare(t *testing.T, raw string, req, rep object) {
	t.Helper()
	// 换行差异不影响按行定位，行尾空白在比较时统一忽略。
	lines := strings.Split(raw, "\n")
	perExampleMatch(t, "请求模板", perExampleBlock(t, lines, perExampleRequestMark), req)
	perExampleMatch(t, "回执节选", perExampleBlock(t, lines, perExampleReplyMark), rep)
}

// perExampleBlock 标记须独占一行，下一行以 ```json 开始，到独占一行的 ``` 结束。
func perExampleBlock(t *testing.T, lines []string, mark string) string {
	t.Helper()
	start := perExampleLine(t, lines, mark)
	// 开始围栏必须紧跟标记，并声明 json 语言。
	if start+1 >= len(lines) || !strings.HasPrefix(strings.TrimSpace(lines[start+1]), "```json") {
		t.Fatalf("标记 %s 下一行不是 json 代码块", mark)
	}
	// 结束围栏独占一行，其间的各行即多行 JSON 原文。
	for end := start + 2; end < len(lines); end++ {
		if strings.TrimSpace(lines[end]) == "```" {
			return strings.Join(lines[start+2:end], "\n")
		}
	}
	t.Fatalf("标记 %s 的代码块缺少结束围栏", mark)
	return ""
}

// perExampleLine 返回独占一行且等于目标文本的行号，找不到即红。
func perExampleLine(t *testing.T, lines []string, want string) int {
	t.Helper()
	for i, line := range lines {
		// 行尾回车与首尾空白不算内容，其余必须整行一致。
		if strings.TrimSpace(line) == want {
			return i
		}
	}
	t.Fatalf("交接文档缺少独占一行的 %s", want)
	return 0
}

// perExampleMatch 文档模板须是合法 JSON，再与实测模板逐项比对。
func perExampleMatch(t *testing.T, name, text string, want object) {
	t.Helper()
	var got any
	// 与实测相同的解码口径，键的先后顺序不影响比较。
	if err := json.Unmarshal([]byte(text), &got); err != nil {
		t.Errorf("%s 模板不是合法 JSON：%v", name, err)
		return
	}
	perExampleDiff(t, name, want, got)
}

// perExampleDiff 逐项比较模板：两侧都是对象时下钻，否则深度比较叶子。
func perExampleDiff(t *testing.T, path string, want, got any) {
	t.Helper()
	// 类型不同同样算不符；期望值已脱敏，文档侧只输出类型。
	if _, ok := want.(map[string]any); !ok {
		if !reflect.DeepEqual(want, got) {
			t.Errorf("模板字段 %s 期望 %q，文档为 %T", path, want, got)
		}
		return
	}
	perExampleDiffObject(t, path, want.(map[string]any), got)
}

// perExampleDiffObject 文档同位置须是对象，再核对缺失与多出的字段。
func perExampleDiffObject(t *testing.T, path string, want map[string]any, got any) {
	t.Helper()
	// 同位置不是对象就无法逐项比对。
	gm, ok := got.(map[string]any)
	if !ok {
		t.Errorf("模板字段 %s 期望对象，文档为 %T", path, got)
		return
	}
	perExampleDiffMissing(t, path, want, gm)
	// 文档多出的字段可能夹带业务信息，同样不允许。
	for name := range gm {
		if _, exists := want[name]; !exists {
			t.Errorf("模板 %s 多出字段 %s", path, name)
		}
	}
}

// perExampleDiffMissing 实测有而文档缺的字段判红，其余逐个递归比较。
func perExampleDiffMissing(t *testing.T, path string, want, got map[string]any) {
	t.Helper()
	for name, wv := range want {
		// 缺失字段直接判红，不再深入。
		gv, exists := got[name]
		if !exists {
			t.Errorf("模板 %s 缺少字段 %s", path, name)
			continue
		}
		perExampleDiff(t, path+"."+name, wv, gv)
	}
}
