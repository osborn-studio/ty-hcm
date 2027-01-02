// 检查原因的代号散在几个包里。从源码收齐全部代号，逐个确认有对应文字，漏写就失败。
package perfile

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// codeText 代号都是大写英文。
var codeText = regexp.MustCompile(`^[A-Z][A-Z0-9_]+$`)

// notCodes 本包和选组包里不是检查原因的大写字样。新增字样要么补文字，要么在这里说明它不是原因。
var notCodes = []string{
	"FTE", "CREATE", "UPDATE", "ENTRY", "HISTORY", // 列名、方式和模板用途
	"REG", "STAFF", "OPENING", "UNVERIFIED", // 组键前缀
	"FULL_TIME", "PART_TIME", "INTERN", "LABOR", "COUNT", "EXEMPT", // 用工和占编选项
	"MISSING_VERSION", "OVERLAP", "COST_UNBALANCED", // 工资名册自己的问题，另有文字
	"PENDING", "ELIGIBLE", "SELECTED", "ACCEPTED", "FAILED", "APPLIED", "RETURNED", // 组的状态
}

// formatCodes 只有这些代号可以写成格式有误。
var formatCodes = []string{"VALUE", "SALARY", "MOBILE", "CARD", "DATE"}

// capitals 收集一段代码里的大写代号。
func capitals(node ast.Node) []string {
	var out []string
	ast.Inspect(node, func(n ast.Node) bool {
		if v, ok := n.(*ast.BasicLit); ok && v.Kind == token.STRING {
			if s, err := strconv.Unquote(v.Value); err == nil && codeText.MatchString(s) {
				out = append(out, s)
			}
		}
		return true
	})
	return out
}

// buildsIssue 判断函数是否直接写出了其他包使用的检查问题，空清单不算。
func buildsIssue(fn ast.Node) bool {
	found := false
	ast.Inspect(fn, func(n ast.Node) bool {
		v, ok := n.(*ast.CompositeLit)
		if !ok || len(v.Elts) == 0 {
			return true
		}
		kind := v.Type
		if list, ok := kind.(*ast.ArrayType); ok {
			kind = list.Elt
		}
		// 单个问题和问题清单两种写法都算。
		name, ok := kind.(*ast.SelectorExpr)
		if ok && name.Sel.Name == "Issue" {
			pkg, ok := name.X.(*ast.Ident)
			found = found || ok && pkg.Name == "perfile"
		}
		return true
	})
	return found
}

// fileCodes 本包和选组包看全部大写字样，其他包只看写出检查问题的函数。
func fileCodes(t *testing.T, path string, whole bool) []string {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	if whole {
		return slices.DeleteFunc(capitals(file), func(s string) bool { return slices.Contains(notCodes, s) })
	}
	var out []string
	for _, d := range file.Decls {
		if !buildsIssue(d) {
			continue
		}
		// 代号从别处传进来就核对不到，必须在同一个函数里写明可能的代号。
		found := capitals(d)
		if len(found) == 0 {
			t.Error("看不出这里会用哪些代号", path)
		}
		out = append(out, found...)
	}
	return out
}

// issueCodes 遍历全部后端内部包，测试文件除外。
func issueCodes(t *testing.T) map[string]string {
	t.Helper()
	codes := map[string]string{}
	err := filepath.WalkDir("..", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		// 自动生成的数据访问代码不写检查原因。
		if d.IsDir() && d.Name() == "ent" {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		dir := filepath.Base(filepath.Dir(path))
		for _, code := range fileCodes(t, path, dir == "perfile" || dir == "perselect") {
			codes[code] = path
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return codes
}

// TestPER0058EveryCode 每个代号都要说明问题和改法，格式没错的不能写成格式有误。
func TestPER0058EveryCode(t *testing.T) {
	codes := issueCodes(t)
	// 先确认几个包都扫到了，避免目录变动后空跑。
	for _, want := range []string{"SALARY", "CROSS_PERSON", "TEMPLATE", "ORIGINAL", "REHIRE", "CAPACITY"} {
		if codes[want] == "" {
			t.Error("没有扫到代号", want)
		}
	}
	for code, path := range codes {
		got, fix := HireLayout.IssueHint(Issue{Column: 1, Code: code})
		if got == "资料有误" || fix == "" {
			t.Error("代号没有对应文字", code, path)
		}
		if strings.HasSuffix(got, "格式有误") && !slices.Contains(formatCodes, code) {
			t.Error("不是格式问题却写成格式有误", code, path)
		}
	}
}
