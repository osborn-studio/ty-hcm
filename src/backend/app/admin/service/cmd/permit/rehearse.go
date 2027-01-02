// 演练只在本机测试库的随机模式里进行，结束后自动删除，碰不到部署库。
package main

import (
	"context"
	"errors"
	"flag"
	"time"
)

var errRehearsal = errors.New("演练没有通过，请检查 PLAT_TEST_DSN 是不是本机的 plat_test，以及账号能否建模式和账号")

// rehearse 真装两步并输出各阶段的结构指纹。
func (c command) rehearse(ctx context.Context, args []string) error {
	if err := parse(flag.NewFlagSet("rehearse", flag.ContinueOnError), args); err != nil {
		return err
	}
	db, err := c.isolated(ctx, c.env("PLAT_TEST_DSN"))
	if err != nil {
		return errRehearsal
	}
	defer db.Close()
	r, err := db.RehearsePER(ctx)
	if err != nil {
		return errRehearsal
	}
	// 只输出指纹和版本，不带随机模式名和账号。
	return c.write(rehearsal{Kind: kindRehearsal, Server: r.Server, Empty: r.Empty.Fingerprint, Created: r.Created.Fingerprint,
		Installed: r.Installed.Fingerprint, Guarded: r.Guarded.Fingerprint, TakenAt: time.Now().UTC().Truncate(time.Second)})
}
