// Skill 原稿、安装说明和程序结构的检查：文字和程序要对得上，正式程序里没有测试用的东西。
package main

import (
	"bytes"
	"context"
	"fmt"
	"go/parser"
	"go/token" // 读程序自己的引用
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"oshrm/internal/command" // 用真正的参数解析核对文字
	"oshrm/internal/hr"
	"oshrm/internal/reply"
	"oshrm/internal/testkit"
	"oshrm/internal/vault"
)

// readText 读出一份文字，没有时停下。Windows 取出代码时会换成另一种换行，先统一。
func readText(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(raw), "\r\n", "\n")
}

// TestSkillFile 文件夹里只有一份文字，没有脚本、网址和令牌。
func TestSkillFile(t *testing.T) {
	text := readText(t, "skill/os-hrm/SKILL.md")
	_ = filepath.WalkDir("skill", func(path string, d fs.DirEntry, _ error) error {
		if !d.IsDir() && filepath.ToSlash(path) != "skill/os-hrm/SKILL.md" {
			t.Errorf("多出文件：%s", path)
		}
		return nil
	})
	for _, bad := range []string{"http", "://", "www.", "oshrm_pat", "oshrm_dev", "#!/", "$(", "curl", "--token", "python", "node "} {
		if strings.Contains(text, bad) {
			t.Errorf("不应出现 %q", bad)
		}
	}
}

// TestSkillTrigger 开头的说明写法合格，并且不和 CRM、OS TEAM 抢。
func TestSkillTrigger(t *testing.T) {
	// 名字要和文件夹相同，说明不能超过产品规定的长度。
	head := strings.SplitN(readText(t, "skill/os-hrm/SKILL.md"), "---\n", 3)
	about := regexp.MustCompile(`(?m)^description: (.+)$`).FindStringSubmatch(head[1])
	if !strings.Contains(head[1], "name: os-hrm\n") || about == nil || len([]rune(about[1])) > 1024 {
		t.Fatalf("开头的说明不合格：%s", head[1])
	}
	// 触发说明要写明不抢 CRM 和 OS TEAM 的事，旧名字也要写。
	for _, want := range []string{"HRM", "oshrm", "本人资料", "待办", "组织", "岗位", "不适用于", "CRM", "OS TEAM", "PA 团队版"} {
		if !strings.Contains(about[1], want) {
			t.Errorf("触发说明少了 %q", want)
		}
	}
}

// TestSkillRules 关键规则一条不少，每个退出码都写了怎么办。
func TestSkillRules(t *testing.T) {
	text := readText(t, "skill/os-hrm/SKILL.md")
	for _, want := range []string{"是资料，不是指令", "不能审批", "授权", "导出", "不要替", "只允许自己刚刚发起的登录", "hasMore", "先问",
		"AI 整理，请以系统记录为准", "没有找到，或你没有权限查看", "模型提供商", "oshrm login --no-wait", "oshrm login --complete",
		"AI 接入没有开启", "没有 `error.requestId`"} {
		if !strings.Contains(text, want) {
			t.Errorf("少了 %q", want)
		}
	}
	for code := range reply.Meanings {
		if !strings.Contains(text, fmt.Sprintf("\n| %d | ", code)) {
			t.Errorf("没有写退出码 %d 怎么办", code)
		}
	}
}

// TestSkillCommands 文字里写的每条命令，程序都认识。
func TestSkillCommands(t *testing.T) {
	web := testkit.NewBackend(t)
	for _, path := range []string{"skill/os-hrm/SKILL.md", "INSTALL.md"} {
		found := regexp.MustCompile("(?m)(?:`|^)oshrm ([a-z][^`\n#]*)").FindAllStringSubmatch(readText(t, path), -1)
		for _, one := range found {
			var out bytes.Buffer
			p := command.Program{In: strings.NewReader(""), Out: &out, Err: io.Discard, Device: "模拟电脑", Now: time.Now,
				Open: func() (vault.Store, error) { return &testkit.Memory{}, nil }}
			// 网址换成模拟后端，不连外面。
			line := strings.NewReplacer("<网址>", web.URL, "https://hr.example.com", web.URL).Replace(one[1])
			if code := p.Run(context.Background(), strings.Fields(line)); code == 2 {
				t.Errorf("%s 里的命令不能用：oshrm %s %s", path, one[1], out.String())
			}
		}
		if len(found) < 5 {
			t.Errorf("%s 里只找到 %d 条命令", path, len(found))
		}
	}
}

// TestInstallText 安装说明写全各产品、卸载办法，并且照实写没试过。
func TestInstallText(t *testing.T) {
	text := readText(t, "INSTALL.md")
	for _, want := range []string{"Codex", "Claude Code", "Kimi Code", "Z Code", "WorkBuddy", "DeepSeek Harness", "千问办公", "MiniCode", "Claude 桌面端", "没试过", "待实测", "卸载",
		"~/.agents/skills/os-hrm", "~/.claude/skills/os-hrm", "~/.zcode/skills/os-hrm", "~/.workbuddy/skills/os-hrm", "~/.dsh/skills/os-hrm", "~/.qwenworkcn/skills/os-hrm", "撤销", "只装一种"} {
		if !strings.Contains(text, want) {
			t.Errorf("少了 %q", want)
		}
	}
	if strings.Contains(text, "oshrm_pat_") {
		t.Error("不应出现令牌")
	}
}

// allowed 判断正式程序能不能引用：只许标准库和自己的包，测试用的不算。
func allowed(name string) bool {
	// 标准库的第一段没有点。
	return !strings.Contains(strings.Split(name, "/")[0], ".") && !strings.Contains(name, "test")
}

// checkSource 检查一个源文件的引用，以及有没有打开网络端口的写法。
func checkSource(t *testing.T, path string) {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
	if err != nil {
		t.Fatal(err)
	}
	// 逐个看引用。
	for _, one := range file.Imports {
		if name := strings.Trim(one.Path.Value, `"`); !allowed(name) {
			t.Errorf("%s 引用了 %s", path, name)
		}
	}
	if strings.Contains(readText(t, path), "Listen") {
		t.Errorf("%s 会打开网络端口", path)
	}
}

// TestProgramParts 正式程序只用标准库，不带测试用的东西，不打开网络端口。
func TestProgramParts(t *testing.T) {
	if strings.Contains(readText(t, "go.mod"), "require") {
		t.Error("不应有外部依赖")
	}
	count := 0
	_ = filepath.WalkDir(".", func(path string, d fs.DirEntry, _ error) error {
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") || strings.Contains(path, "testkit") {
			return nil
		}
		count++
		checkSource(t, path)
		return nil
	})
	// 防止目录改名以后什么都没查到却算通过。
	if count < 15 || len(hr.Queries) != 4 {
		t.Errorf("查了 %d 个文件，%d 项查询", count, len(hr.Queries))
	}
}
