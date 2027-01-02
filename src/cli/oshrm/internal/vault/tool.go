package vault

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"oshrm/internal/reply"
)

// 系统自带的钥匙串工具，只认固定位置，不按搜索路径找。编译时可以换掉，供走查使用假工具。
var (
	macTool   = "/usr/bin/security"    // macOS 自带
	linuxTool = "/usr/bin/secret-tool" // Linux 桌面的 libsecret
)

// toolWait 最多等多久。钥匙串锁着时系统会弹窗，没有人看着也不能一直等。
const toolWait = 30 * time.Second

// 钥匙串里的名字。两个值都不含秘密，可以出现在进程参数里。
const (
	service = "oshrm" // 服务名
	account = "login" // 条目名
)

// action 一次工具调用。秘密只能放在 input 里。
type action struct {
	args  []string // 进程参数，同一台电脑上的其他程序看得到
	input string   // 标准输入，别人看不到
}

// toolStore 通过系统自带的工具读写钥匙串。
type toolStore struct {
	path    string                           // 工具位置
	load    action                           // 读取
	clear   action                           // 清除
	save    func(value string) action        // 保存
	missing func(code int, said string) bool // 判断「本来就没有」
}

// systemTool 返回这个系统的钥匙串工具，没有时返回空。
func systemTool(platform string, getenv func(string) string) string {
	if platform == "darwin" {
		return macTool
	}
	// Linux 没有桌面会话时，钥匙串服务也不存在。
	if platform == "linux" && getenv("DBUS_SESSION_BUS_ADDRESS") != "" {
		return linuxTool
	}
	return ""
}

// toolFor 给出每种系统的调用写法。
func toolFor(platform, path string) (toolStore, bool) {
	switch platform {
	case "darwin":
		return macStore(path), true
	case "linux":
		return linuxStore(path), true
	}
	return toolStore{}, false
}

// macStore 用交互方式保存，命令从标准输入读，令牌就不会出现在进程参数里。
func macStore(path string) toolStore {
	return toolStore{
		path:  path,
		load:  action{args: []string{"find-generic-password", "-s", service, "-a", account, "-w"}},
		clear: action{args: []string{"delete-generic-password", "-s", service, "-a", account}},
		// 内容只含字母、数字、横线和下划线，不会破坏引号。
		save: func(value string) action {
			line := fmt.Sprintf("add-generic-password -U -s \"%s\" -a \"%s\" -w \"%s\"\n", service, account, value)
			return action{args: []string{"-i"}, input: line}
		},
		// 44 是系统规定的「没有这一条」。
		missing: func(code int, _ string) bool { return code == 44 },
	}
}

// linuxStore 保存时工具从标准输入读内容。
func linuxStore(path string) toolStore {
	return toolStore{
		path:  path,
		load:  action{args: []string{"lookup", "service", service, "account", account}},
		clear: action{args: []string{"clear", "service", service, "account", account}},
		save: func(value string) action {
			return action{args: []string{"store", "--label=oshrm", "service", service, "account", account}, input: value}
		},
		// 没有找到时返回 1 且不说话，说了话就是出错。
		missing: func(code int, said string) bool { return code == 1 && said == "" },
	}
}

// encode 换成只含字母、数字、横线和下划线的写法。
func encode(data []byte) string {
	return base64.RawURLEncoding.EncodeToString(data)
}

// Load 读出并还原，没有时返回空。
func (s toolStore) Load() ([]byte, error) {
	out, err := s.run(s.load)
	if err != nil || out == "" {
		return nil, err
	}
	data, err := base64.RawURLEncoding.DecodeString(out)
	if err != nil {
		return nil, reply.NewFault(reply.Internal, "钥匙串里的登录信息读不懂", "请运行 oshrm logout，再重新登录")
	}
	return data, nil
}

// Save 存完再读一遍，确认真的存上了。
func (s toolStore) Save(data []byte) error {
	if len(data) > sizeLimit {
		return reply.NewFault(reply.Internal, "登录信息过大，没有保存", "请联系系统管理员")
	}
	if _, err := s.run(s.save(encode(data))); err != nil {
		return err
	}
	back, err := s.Load()
	if err != nil {
		return err
	}
	// 交互方式不一定报告失败，所以以读回来的内容为准。
	if !bytes.Equal(back, data) {
		return reply.NewFault(reply.Internal, "系统钥匙串没有存上登录信息", "请确认钥匙串已解锁，再重新登录")
	}
	return nil
}

// Clear 清除这一条。
func (s toolStore) Clear() error {
	_, err := s.run(s.clear)
	return err
}

// run 运行一次工具。报错只写代码，不带工具说的话，以免带出令牌。
func (s toolStore) run(a action) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), toolWait)
	defer cancel()
	cmd := exec.CommandContext(ctx, s.path, a.args...)
	var out, said bytes.Buffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr = strings.NewReader(a.input), &out, &said
	// 到时间以后连同它留下的管道一起放弃，不能卡住。
	cmd.WaitDelay = time.Second
	err := cmd.Run()
	var exit *exec.ExitError
	// 本来就没有，不算出错。
	if errors.As(err, &exit) && s.missing(exit.ExitCode(), said.String()) {
		return "", nil
	}
	if err != nil {
		code := cmd.ProcessState.ExitCode()
		return "", reply.NewFault(reply.Internal, fmt.Sprintf("系统钥匙串拒绝了请求（%s，代码 %d）", filepath.Base(s.path), code),
			"请确认钥匙串已解锁，并允许本程序使用，再试一次")
	}
	return strings.TrimSpace(out.String()), nil
}
