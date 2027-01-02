// oshrm 是 HRM 的只读命令行工具，也可以用 oshrm mcp 供 AI 工具调用。
package main

import (
	"context"
	"os"
	"time"

	"oshrm/internal/command"
	"oshrm/internal/vault"
)

// main 组装真实的外部条件，再按结果返回退出码。
func main() {
	// 三个都是终端才算有人看着，提示写在标准错误，被转走时本人看不到。
	attended := command.Terminal(os.Stdin) && command.Terminal(os.Stdout) && command.Terminal(os.Stderr)
	p := command.Program{In: os.Stdin, Out: os.Stdout, Err: os.Stderr, Attended: attended,
		Sleep: time.Sleep, Device: device(), Now: time.Now, Open: vault.Open}
	os.Exit(p.Run(context.Background(), os.Args[1:]))
}

// device 返回这台电脑的名字，读不出来时由后面给一个说法。
func device() string {
	name, _ := os.Hostname()
	return command.DeviceName(name)
}
