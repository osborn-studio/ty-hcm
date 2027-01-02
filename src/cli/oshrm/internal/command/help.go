package command

import (
	"strconv"

	"oshrm/internal/hr"
	"oshrm/internal/reply"
)

// command 一个命令的说明，同时决定它接受哪些选项。
type command struct {
	Command string   `json:"command"`           // 写法
	About   string   `json:"about"`             // 用途
	Options []option `json:"options,omitempty"` // 选项
}

// option 一个选项的说明。
type option struct {
	Name  string `json:"name"`            // 写法
	Value string `json:"value,omitempty"` // 后面要写什么，空表示不带值
	About string `json:"about"`           // 用途
}

// pageFlags 翻页选项和取数参数的对应。
var pageFlags = map[string]string{"--page": "page", "--page-size": "pageSize"}

// pageOptions 能翻页的查询都有的两个选项。
var pageOptions = []option{
	{Name: "--page", Value: "页数", About: "第几页，从 1 开始，默认 1"},
	{Name: "--page-size", Value: "条数", About: "每页条数，1 到 100，默认 20"},
}

// loginOptions 登录的选项。没有直接给令牌的选项。
var loginOptions = []option{
	{Name: "--server", Value: "网址", About: "HRM 的网址，第一次登录时要写，以后不用"},
	{Name: "--no-wait", About: "马上返回网址和短码，不等待。AI 工具要用这个"},
	{Name: "--complete", About: "本人在网页上允许以后，取回登录结果"},
}

// commands 列出全部命令，查询部分来自和 MCP 共用的清单。
func commands() []command {
	list := []command{
		{Command: "login", About: "登录。显示网址和短码，由本人在网页上点「允许」", Options: loginOptions},
		{Command: "logout", About: "删除本机的登录信息"},
		{Command: "status", About: "查看有没有登录、能读哪几项、哪天到期"},
	}
	// 查询不另写一份，增加查询时说明会跟着变。
	for _, q := range hr.Queries {
		c := command{Command: q.Command, About: q.About}
		if q.Paged {
			c.Options = pageOptions
		}
		list = append(list, c)
	}
	return append(list, command{Command: "mcp", About: "供 AI 工具以 MCP 方式启动，不用自己运行"},
		command{Command: "help", About: "查看这份说明"}, command{Command: "version", About: "查看版本"})
}

// lookup 按写法找命令。
func lookup(name string) (command, bool) {
	for _, c := range commands() {
		if c.Command == name {
			return c, true
		}
	}
	return command{}, false
}

// option 找出命令接受的选项。
func (c command) option(name string) (option, bool) {
	for _, o := range c.Options {
		if o.Name == name {
			return o, true
		}
	}
	return option{}, false
}

// guide 全部命令和退出码的说明。
func guide() reply.Document {
	codes := map[string]string{}
	for code, text := range reply.Meanings {
		codes[strconv.Itoa(code)] = text
	}
	return reply.Done(map[string]any{"version": hr.Version, "about": "只读查询本人在 HRM 里的资料、待办、组织和岗位",
		"commands": commands(), "exitCodes": codes}, nil)
}
