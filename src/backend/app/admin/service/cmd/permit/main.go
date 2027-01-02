// 建库许可命令。清点、演练和签发分开执行，连数据库的步骤不碰私钥，签发不连数据库。
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	// 连接规则全部由 localdb 决定。
	"go-wind-admin/app/admin/service/internal/localdb"
)

// 报错只用固定文案，不带路径、账号、连接信息和驱动原文。
var (
	errUsage = errors.New(`用法
  permit inventory -retired 停用账号[,停用账号]                    只读清点目标库，用 PLAT_DSN 连接
  permit rehearse                                                  在测试库里演练，用 PLAT_TEST_DSN 连接
  permit sign -inventory 清单 -rehearsal 演练结果 -key 私钥文件 [-minutes 1到60]   签发许可，不连接数据库`)
	errOutput = errors.New("结果没有写完整，请重新执行")
)

// opener 打开一个受限的数据库连接。
type opener func(context.Context, string) (*localdb.Database, error)

// command 注入输入输出和连接方式，结果与给人看的说明分开输出。
type command struct {
	in       io.Reader           // 签发人的确认
	out      io.Writer           // 清单、演练结果或许可
	tip      io.Writer           // 给人看的说明
	env      func(string) string // 只用来取连接串
	open     opener              // 目标库，正式命令只用 localdb.Open
	isolated opener              // 演练库，正式命令只用 localdb.OpenTest
}

// main 失败时只打印固定的原因，不打印异常原文。
func main() {
	c := command{in: os.Stdin, out: os.Stdout, tip: os.Stderr, env: os.Getenv, open: localdb.Open, isolated: localdb.OpenTest}
	if err := execute(c, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// execute 限制清点和演练的总时长。
func execute(c command, args []string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	return c.run(ctx, args)
}

// run 识别子命令，认不出来就只给用法。
func (c command) run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errUsage
	}
	// 只有签发不需要连接，所以不传入时限。
	switch args[0] {
	case "inventory":
		return c.inventory(ctx, args[1:])
	case "rehearse":
		return c.rehearse(ctx, args[1:])
	case "sign":
		return c.sign(args[1:])
	}
	return errUsage
}

// parse 解析参数。标准库的报错会复述参数内容，这里全部丢弃。
func parse(set *flag.FlagSet, args []string) error {
	// 连用法也不输出，统一由调用处给固定文案。
	set.SetOutput(io.Discard)
	set.Usage = func() {}
	if set.Parse(args) != nil || set.NArg() != 0 {
		return errUsage
	}
	return nil
}

// write 输出一份记录，写入失败不报告成功。
func (c command) write(record any) error {
	e := json.NewEncoder(c.out)
	e.SetIndent("", "  ")
	if e.Encode(record) != nil {
		return errOutput
	}
	return nil
}
