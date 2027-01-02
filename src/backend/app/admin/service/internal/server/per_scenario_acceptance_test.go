// 0071 对照审批过的场景与逐例审阅记录。静态核证不能代替实际运行或下游签收。
package server_test

import (
	"crypto/sha256"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// TestPER0071Checklist 核对动作、结果、原卡和证据绑定是否仍是审过的版本。
func TestPER0071Checklist(t *testing.T) {
	readAcceptance71(t)
}

// TestPER0071Scenarios 逐项核对登记和测试体，指定执行清单时再核对覆盖结论与运行结果。
func TestPER0071Scenarios(t *testing.T) {
	book := readAcceptance71(t)
	book.results = currentExecution71(t)
	// 按 PRD 顺序输出，便于单独重查一项。
	for _, row := range book.cases {
		t.Run(row[0], func(t *testing.T) {
			book.verify(t, row)
		})
	}
	t.Run("补充证据", book.verifySupplement)
}

// verifySupplement 合并后主表未引用的补充记录仍要核实，不能用另一分支的结论代签。
func (b *acceptance71) verifySupplement(t *testing.T) {
	t.Helper()
	extra := maps.Clone(b.proofs)
	for _, row := range b.cases {
		for _, id := range strings.Split(row[7], "、") {
			delete(extra, id)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(extra)) {
		b.verifyProof(t, extra[id])
	}
}

// 审阅摘要绑定验收范围、快照、用例结论及证据全表，防止误换成另一条真实但无关的测试。
const reviewed71 = "e8237ab64b2de5e374f4c4d05d297263d7156a7fe2dfb65da7cba4075367fd19"

// acceptance71 直接使用卡片里的两张表，不另维护场景副本。
type acceptance71 struct {
	results execution71          // 当前运行清单，精确到包和测试全名
	cases   [][]string           // 按计划顺序逐项列出的动作、预期、责任、核查判断及证据
	proofs  map[string][]string  // 证据号对应的核验批次、文件和测试全名
	files   map[string]*source71 // 同一个文件只读取和解析一次
}

// source71 保存当前工作区证据状态，未合入的文件也须展示给引用它的每个场景。
type source71 struct {
	tests map[string]bool // 具有非空函数体的顶层测试
	err   error           // 读取或解析失败原因
}

// document71 从 server 包相对路径取文档，缺失或不在仓库时禁止默认为空表。
func document71(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("../../../../../../..", name))
	// 缺少文档时明确给出文件名。
	if err != nil {
		t.Fatal(err)
	}
	// 统一换行，避免平台差异改变审阅记录。
	return strings.ReplaceAll(string(data), "\r\n", "\n")
}

// table71 只读取指定表头下的连续行，遇到多列、少列或空值即拒绝。
func table71(t *testing.T, doc, header string) [][]string {
	t.Helper()
	_, tail, ok := strings.Cut(doc, header+"\n")
	// 要求表头唯一，防止用第二份表隐藏未审条目。
	if !ok || strings.Contains(tail, header+"\n") {
		t.Fatalf("找不到唯一表头 %s", header)
	}
	lines, _, _ := strings.Cut(tail, "\n\n")
	var rows [][]string
	// 第一行是 Markdown 分隔线。
	for _, line := range strings.Split(strings.TrimSpace(lines), "\n")[1:] {
		row := strings.Split(strings.TrimSuffix(strings.TrimPrefix(line, "| "), " |"), " | ")
		// 不接受缺字段的审阅记录。
		if len(row) != strings.Count(header, "|")-1 || slices.Contains(row, "") {
			t.Fatalf("表格缺列或空值 %s", line)
		}
		rows = append(rows, row)
	}
	return rows
}

// checkSources71 逐字比对 PRD 第七节、主计划的责任卡和原号决定，摘要不能替代预期。
func checkSources71(t *testing.T, prd string, rows [][]string) {
	t.Helper()
	plan := document71(t, "plans/756044-20261224-plan.md")
	cases := table71(t, prd, "| 编号 | 对应需求 | 操作与通过条件 |")
	tasks := table71(t, plan, "| 用例 | 业务核对点 | 设计章节 | 任务 | 批次 |")
	originals := table71(t, plan, "| 问次 | 原号 | 问题及已定处理 | 卡号 | 复核用例 |")
	// 总量和次序同时固定，不能少一项再重复另一项。
	if len(cases) != 124 || len(tasks) != len(cases) || len(originals) != 23 || len(rows) != len(cases)+len(originals) {
		t.Fatalf("场景 %d，分工 %d，原号 %d，记录 %d", len(cases), len(tasks), len(originals), len(rows))
	}
	// 案例原文和任务分工分别取自两个来源。
	for i, c := range cases {
		row := rows[i]
		// 不使用主计划摘要代替完整预期。
		if row[0] != c[0] || tasks[i][0] != c[0] || row[1] != tasks[i][3] || row[3] != c[2] {
			t.Fatalf("%s 动作、预期或责任卡与来源不一致", c[0])
		}
	}
	checkDecisions71(t, prd, originals, rows[len(cases):])
}

// innerLink71 匹配需求文档的页内链接，这种链接抄到计划里就打不开，只留文字比对。
var innerLink71 = regexp.MustCompile(`\[([^\]]+)\]\(#[^)]+\)`)

// checkDecisions71 对照 PRD 6.14 已确认做法。主计划把两处分号排成逗号。
func checkDecisions71(t *testing.T, prd string, questions, rows [][]string) {
	t.Helper()
	answers := make(map[string]string)
	// 同一个问次可能有多个原号，用原号查决定。
	for _, q := range table71(t, prd, "| 序号 | 问题 | 已确认的做法 | 影响 |") {
		answers[q[0]] = q[1] + "？" + strings.ReplaceAll(innerLink71.ReplaceAllString(q[2], "$1"), "；", "，")
	}
	// 一一消费，防止重复号覆盖漏项。
	for i, q := range questions {
		row := rows[i]
		if row[0] != "原"+q[1] || row[1] != q[3] || answers[q[1]] != q[2] || row[3] != q[2]+"（"+q[4]+"）" {
			t.Fatalf("原%s 业务决定、复核用例或责任卡不一致", q[1])
		}
		delete(answers, q[1])
	}
	// PRD 新增的决定也需分配责任卡。
	if len(answers) != 0 {
		t.Fatalf("未核业务决定 %v", answers)
	}
}

// checkReview71 保护人工审阅关联，更新摘要前必须重新检查变化的动作、预期及断言。
func checkReview71(t *testing.T, prd, card string) {
	t.Helper()
	var audit strings.Builder
	// 6.15 包含混合用例的拆分范围，范围变化须重新判定归属。
	start := strings.Index(prd, "### 6.15 ")
	end := strings.Index(prd, "### 6.16 ")
	if start < 0 || end <= start {
		t.Fatal("未定位到 PRD 6.15 验收范围")
	}
	audit.WriteString(prd[start:end])
	// 卡片只绑定证据和快照，允许在卡内继续补记执行记录。
	for line := range strings.Lines(card) {
		if strings.HasPrefix(line, "- b") || strings.HasPrefix(line, "| ") {
			audit.WriteString(line)
		}
	}
	// 已有的证据不能直接移植到不同业务结论。
	if got := fmt.Sprintf("%x", sha256.Sum256([]byte(audit.String()))); got != reviewed71 {
		t.Fatalf("0071 验收范围或核证表已变化，需逐项复核断言与版本。当前摘要 %s", got)
	}
}

// readAcceptance71 建立可追溯索引，任何部分核证也须能定位到具体断言。
func readAcceptance71(t *testing.T) *acceptance71 {
	t.Helper()
	card := document71(t, "plans/756044/tasks/0071-756044-task.md")
	prd := document71(t, "docs/prd/modules/PER-员工与任职-prd.md")
	book := &acceptance71{proofs: make(map[string][]string), files: make(map[string]*source71)}
	book.cases = table71(t, card, "| 用例 | 原卡 | 范围 | 动作与预期 | 已核断言 | 结论 | 建议补测位置与缺口 | 证据 |")
	checkSources71(t, prd, book.cases)
	// 限制到 internal 内的测试文件，拒绝重复或越界登记。
	for _, p := range table71(t, card, "| 证据 | 核验批次 | 文件 | 测试 |") {
		if book.proofs[p[0]] != nil || p[1] != "本轮" || !filepath.IsLocal(p[2]) || !strings.HasSuffix(p[2], "_test.go") {
			t.Fatalf("重复或非法证据 %v", p)
		}
		book.proofs[p[0]] = p
	}
	// 先给出具体断链原因，再核人工结论是否变动。
	for _, row := range book.cases {
		book.checkLinks(t, row)
	}
	checkReview71(t, prd, card)
	return book
}

// checkLinks 只有 P09 由 PRD 6.15 整例移交，有覆盖结论就必须列出真实证据。
func (b *acceptance71) checkLinks(t *testing.T, row []string) {
	t.Helper()
	covered, partial := row[5] == "已覆盖", row[5] == "部分覆盖"
	outside := row[0] == "P09" && row[2] == "后续·薪酬 B4" && row[5] == "属于前端或后续"
	// 缺口与证据必须符合所填结论，不能将无证据的本期用例改成移交。
	waiting := row[5] == "等用户决定" && row[0] == "P113"
	if !covered && !partial && !outside && !waiting && row[5] != "没有覆盖" {
		t.Fatalf("%s 范围或结论无效", row[0])
	}
	if (covered || outside) != (row[6] == "—") || (covered || partial || waiting) != (row[7] != "无") {
		t.Fatalf("%s 证据、缺口与结论矛盾", row[0])
	}
	b.checkProofIDs(t, row)
}

// checkProofIDs 有断言时每个引用都须落到实际文件和测试。
func (b *acceptance71) checkProofIDs(t *testing.T, row []string) {
	t.Helper()
	if row[7] != "无" {
		for _, id := range strings.Split(row[7], "、") {
			if b.proofs[id] == nil {
				t.Fatalf("%s 找不到证据 %s", row[0], id)
			}
		}
	}
}

// scanSource71 用语法树识别测试，注释、字符串、同名方法或空函数均不是证明。
func scanSource71(name string) *source71 {
	data, err := os.ReadFile(filepath.Join("..", name))
	// 本批快照未合入时要明确指出缺少的文件。
	if err != nil {
		return &source71{err: err}
	}
	file, err := parser.ParseFile(token.NewFileSet(), name, data, parser.SkipObjectResolution)
	// 语法错误不能作为可执行的证据。
	if err != nil {
		return &source71{err: err}
	}
	out := &source71{tests: make(map[string]bool)}
	// 仅索引非空的顶层测试，执行结果另查本轮清单。
	for _, decl := range file.Decls {
		f, ok := decl.(*ast.FuncDecl)
		if ok && f.Recv == nil && strings.HasPrefix(f.Name.Name, "Test") && f.Body != nil && len(f.Body.List) > 0 {
			out.tests[f.Name.Name] = true
		}
	}
	return out
}

// verify 无清单时仍查验全部引用，提供清单后逐场景报告缺口。
func (b *acceptance71) verify(t *testing.T, row []string) {
	t.Helper()
	// 移交只核范围，禁止将其计入已覆盖数。
	if b.results != nil && row[5] == "属于前端或后续" {
		t.Skip(row[5], row[2], row[4])
	}
	// 只有整例覆盖不算缺口，待决定的用例也按证据结果核对。
	if b.results != nil && row[5] != "已覆盖" {
		t.Errorf("%s，原卡 %s，%s", row[5], row[1], row[6])
	}
	if row[7] == "无" {
		return
	}
	for _, id := range strings.Split(row[7], "、") {
		b.verifyProof(t, b.proofs[id])
	}
}

// verifyProof 只认本次运行所在工作树，单有远端分支或同名函数不能代签。
func (b *acceptance71) verifyProof(t *testing.T, p []string) {
	t.Helper()
	pkg := "go-wind-admin/app/admin/service/internal/" + filepath.ToSlash(filepath.Dir(p[2]))
	file := b.files[p[2]]
	// 不跨场景重复解析同一份代码。
	if file == nil {
		file = scanSource71(p[2])
		b.files[p[2]] = file
	}
	// 相同名字不能跨包代替，也不能拿上次静态审阅代替运行。
	switch {
	case file.err != nil:
		t.Errorf("%s %s %s 无法读取测试 %v", p[0], p[1], p[3], file.err)
	case !file.tests[p[3]]:
		t.Errorf("%s %s %s 找不到测试体 %s", p[0], p[1], p[2], p[3])
	case b.results != nil && !b.results.passed(pkg, p[3]):
		t.Errorf("%s 本轮缺少完整通过记录 %s/%s", p[0], pkg, p[3])
	}
}
