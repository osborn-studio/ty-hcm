// 受控开通命令只访问本机已准备的开发库或已登记的部署库。审批比对阶段不打开数据库，绝不从参数接收口令。
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/app/admin/service/internal/provision"
)

// command 仅在此进程注入本机受控连接和输入输出，不注册 HTTP 接口。
type command struct {
	out  io.Writer                                                // 最小化回执或审批摘要
	env  func(string) string                                      // 仅从当前进程环境取得敏感配置
	open func(context.Context, string) (*localdb.Database, error) // 正式命令仅允许 localdb.Open
}

// main 失败只返回受控分类，不打印原始异常、申请数据或凭据。
func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "用法 provision prepare、provision review 或 provision apply，申请从标准输入读取")
		os.Exit(1)
	}
	c := command{out: os.Stdout, env: os.Getenv, open: localdb.Open}
	if err := execute(c, os.Args[1]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// execute 限制等待锁和数据库的总时长，失败后可使用原申请号重查。
func execute(c command, mode string) error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	return c.run(ctx, mode, os.Stdin)
}

// run 先核对已批准的申请摘要。review 仅供复核，不能自动触发开通。
func (c command) run(ctx context.Context, mode string, raw io.Reader) error {
	if mode == "prepare" {
		return c.prepare(ctx)
	}
	in, err := decode(raw)
	if err != nil {
		return provision.ErrInvalid
	}
	digest, err := provision.Digest(in)
	if err != nil {
		return err
	}
	if mode == "review" {
		return c.printStatus(digest)
	}
	if mode != "apply" || digest != c.env("PLAT_PROVISION_APPROVED_DIGEST") {
		return errors.New("申请与独立核准摘要不符，未连接数据库")
	}
	return c.submit(ctx, in)
}

// printStatus 命令输出只含核准摘要或准备结果，写入失败不报告成功。
func (c command) printStatus(status string) error {
	if _, err := fmt.Fprintln(c.out, status); err != nil {
		return provision.ErrUnavailable
	}
	return nil
}

// prepare 仅走项目已有的 Ent 与补充约束迁移，不运行引导、不初始化任何客户。
func (c command) prepare(ctx context.Context) error {
	db, err := c.open(ctx, c.env("PLAT_DSN"))
	if err != nil {
		return provision.ErrUnavailable
	}
	defer db.Close()
	if err = db.Prepare(ctx); err != nil {
		return errors.New("结构准备失败。有新回执就看里面的 Stage 和 Verified，没有就先查许可、公钥和有效期")
	}
	return c.printStatus("PREPARED")
}

// submit 初次创建才允许使用初始口令。旧企业资料不能用于重置现有身份。
func (c command) submit(ctx context.Context, in provision.Input) error {
	in.Password = c.env("PLAT_PASSWORD")
	db, err := c.open(ctx, c.env("PLAT_DSN"))
	if err != nil {
		return provision.ErrUnavailable
	}
	defer db.Close()
	row, err := provision.Apply(ctx, db.Client, in)
	if err != nil {
		return err
	}
	// 回执输出失败不做第二次写入。调用人按原号重查。
	if err = json.NewEncoder(c.out).Encode(row); err != nil {
		return provision.ErrUnavailable
	}
	return nil
}
