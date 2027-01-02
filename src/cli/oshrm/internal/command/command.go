// Package command 是命令行入口：读懂参数、分派，再写出一份完整的 JSON。
package command

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"oshrm/internal/hr"
	"oshrm/internal/mcp"
	"oshrm/internal/reply"
	"oshrm/internal/vault"
)

// Program 运行一次需要的全部外部条件，测试时整体替换。
type Program struct {
	In       io.Reader                   // 标准输入，只有 mcp 用
	Out      io.Writer                   // 标准输出，只写一份 JSON
	Err      io.Writer                   // 标准错误，写给人看的提示
	Attended bool                        // 有没有人在终端前看着
	Sleep    func(time.Duration)         // 等待
	Device   string                      // 这台电脑的名字
	Now      func() time.Time            // 当前时间
	Open     func() (vault.Store, error) // 打开登录信息，用到时才打开
}

// deviceLimit 电脑名字最多多少个字，和接口约定一致。
const deviceLimit = 64

// DeviceName 整理电脑名字，显示在网页的允许页上，让本人认出是哪台。
func DeviceName(host string) string {
	name := []rune(reply.Clean(strings.TrimSuffix(host, ".local")))
	if len(name) == 0 {
		return "未命名的电脑"
	}
	return string(name[:min(len(name), deviceLimit)])
}

// helpHint 写法不对时的下一步。
const helpHint = "请运行 oshrm help 查看全部命令"

// bad 写法不对时的报错。不重复用户写的内容，里面可能有口令。
func bad(message string) reply.Document {
	return reply.Failed(reply.NewFault(reply.Validation, message, helpHint))
}

// Run 运行一次，返回退出码。
func (p Program) Run(ctx context.Context, args []string) int {
	d, silent := p.do(ctx, args)
	// mcp 的标准输出只有协议消息，正常结束时不再写别的。
	if !silent {
		_, _ = p.Out.Write(d.Encode(p.Attended))
	}
	return d.Exit()
}

// do 读懂参数并执行。silent 表示标准输出已经用作别的用途。
func (p Program) do(ctx context.Context, args []string) (d reply.Document, silent bool) {
	in, err := parse(args)
	if err != nil {
		return reply.Failed(reply.AsFault(err)), false
	}
	// 看说明和版本不需要登录信息。
	if d, ok := about(in.name); ok {
		return d, false
	}
	store, err := p.Open()
	if err != nil {
		return reply.Failed(reply.AsFault(err)), false
	}
	// 命令行和 MCP 共用同一个取数入口，只有来源不同。
	s := hr.Service{Store: store, Channel: "cli", Device: p.Device, Now: p.Now}
	if in.name == "mcp" {
		return p.serve(ctx, s)
	}
	return p.dispatch(ctx, s, in), false
}

// about 回答说明和版本。
func about(name string) (reply.Document, bool) {
	switch name {
	case "help":
		return guide(), true
	case "version":
		return reply.Done(map[string]string{"version": hr.Version}, nil), true
	}
	return reply.Document{}, false
}

// serve 以 MCP 方式运行，直到对方关闭输入。
func (p Program) serve(ctx context.Context, s hr.Service) (reply.Document, bool) {
	s.Channel = "mcp"
	if err := mcp.Serve(ctx, p.In, p.Out, mcp.Server{Service: s, Log: p.Err}); err != nil {
		fmt.Fprintln(p.Err, "标准输入读不下去了，已结束")
		return reply.Failed(reply.AsFault(err)), true
	}
	return reply.Done(nil, nil), true
}

// dispatch 执行需要登录信息的命令。
func (p Program) dispatch(ctx context.Context, s hr.Service, in input) reply.Document {
	switch in.name {
	case "login":
		return p.login(ctx, s, in)
	case "logout":
		return s.Logout()
	case "status":
		return s.Status(ctx)
	}
	// 剩下的都是查询，和 MCP 用同一张清单。
	for _, q := range hr.Queries {
		if q.Command == in.name {
			return query(ctx, s, q, in)
		}
	}
	return bad("没有这个命令")
}

// query 核对页数后查询。
func query(ctx context.Context, s hr.Service, q hr.Query, in input) reply.Document {
	given := map[string]int{}
	for flag, name := range pageFlags {
		raw, ok := in.flags[flag]
		if !ok {
			continue
		}
		// 不是整数就当场说明，不重复用户写的内容。
		number, err := strconv.Atoi(raw)
		if err != nil {
			return bad(flag + " 后面要写整数")
		}
		given[name] = number
	}
	page, err := q.Page(given)
	if err != nil {
		return reply.Failed(reply.AsFault(err))
	}
	return s.Run(ctx, q, page)
}

// login 发起或完成登录。没有人看着时马上返回短码，不等待。
func (p Program) login(ctx context.Context, s hr.Service, in input) reply.Document {
	_, complete := in.flags["--complete"]
	_, leave := in.flags["--no-wait"]
	server, moved := in.flags["--server"]
	// 取结果时不能同时发起新的登录。
	if complete && (leave || moved) {
		return bad("--complete 要单独使用")
	}
	if complete {
		return s.Collect(ctx)
	}
	d := s.Start(ctx, server)
	if d.Status != reply.PendingLogin || leave || !p.Attended {
		return d
	}
	// 提示写到标准错误，标准输出仍然只有最后那一份 JSON。
	fmt.Fprintf(p.Err, "请在浏览器打开：%s\n核对短码：%s\n%s。\n正在等待……\n", d.Login.VerificationURL, d.Login.UserCode, d.Next.Message)
	return s.Await(ctx, p.Sleep)
}

// input 读懂以后的参数。
type input struct {
	name  string            // 命令
	flags map[string]string // 选项和值，不带值的选项值为空
}

// screen 先看整行：拦住直接给令牌的写法，再看是不是要看说明。
func screen(args []string) (help bool, err error) {
	for _, arg := range args {
		// 参数会留在命令记录和进程列表里，所以不接受令牌。
		if arg == "--token" || strings.HasPrefix(arg, "--token=") {
			return false, reply.NewFault(reply.Validation, "不接受令牌：写在命令里会留下记录", "请运行 oshrm login，由本人在网页上点「允许」")
		}
		help = help || arg == "--help" || arg == "-h"
	}
	return help, nil
}

// parse 读懂参数。命令写在前面，选项写在后面。
func parse(args []string) (input, error) {
	in := input{flags: map[string]string{}}
	help, err := screen(args)
	// 要看说明时，别的参数都不用管。
	if err != nil || help {
		in.name = "help"
		return in, err
	}
	// 第一个选项之前的都是命令。
	split := slices.IndexFunc(append(args, "-"), func(arg string) bool { return strings.HasPrefix(arg, "-") })
	in.name = strings.Join(args[:split], " ")
	if len(args) == 1 && args[0] == "--version" {
		in.name, split = "version", 1
	}
	c, ok := lookup(in.name)
	if !ok {
		return in, reply.NewFault(reply.Validation, "没有这个命令", helpHint)
	}
	return in, in.take(c, args[split:])
}

// take 读出选项。不认识、重复、缺少值的都拒绝。
func (in input) take(c command, rest []string) error {
	for len(rest) > 0 {
		name, value, joined := strings.Cut(rest[0], "=")
		rest = rest[1:]
		o, ok := c.option(name)
		_, again := in.flags[name]
		if !ok || again {
			return reply.NewFault(reply.Validation, "有不认识或重复的选项", helpHint)
		}
		// 值可以用等号连着写，也可以写在后面。
		if o.Value != "" && !joined && len(rest) > 0 {
			value, rest, joined = rest[0], rest[1:], true
		}
		if joined != (o.Value != "") || joined && (value == "" || strings.HasPrefix(value, "--")) {
			return reply.NewFault(reply.Validation, name+" 的写法不对", helpHint)
		}
		in.flags[name] = value
	}
	return nil
}
