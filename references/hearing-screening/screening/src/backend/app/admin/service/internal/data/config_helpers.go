package data

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ConfigDirEnv 配置目录的环境变量名
const ConfigDirEnv = "CONFIG_DIR"

// ResolveConfigDir 查找配置目录，按优先级检查：
// 1. CONFIG_DIR 环境变量
// 2. 启动参数 -c/--conf
// 3. 常见相对路径
//
// ⚠️ 第 2 项不可省略：admin-server 与 mobile-server 共用本函数，但配置目录不同
// （configs / configs-mobile）。缺失时 mobile-server 以 `-c ./configs-mobile` 启动
// 仍会落到 ./configs，而 wechat.yaml 只存在于 configs-mobile —— 读取失败后
// NewWechatMiniConfig 静默回落占位凭据，微信 code2Session 恒报「40013 invalid appid」，
// 本地小程序登录 100% 不可用且错误信息完全指不到根因。
func ResolveConfigDir() string {
	if dir := os.Getenv(ConfigDirEnv); dir != "" {
		return dir
	}
	if dir := confDirFromArgs(os.Args[1:]); dir != "" {
		if abs, err := filepath.Abs(dir); err == nil {
			if info, statErr := os.Stat(abs); statErr == nil && info.IsDir() {
				return abs
			}
		}
	}

	candidates := []string{
		"configs",
		"../../configs",
		"../../../configs",
		"app/admin/service/configs",
	}

	for _, path := range candidates {
		absPath, err := filepath.Abs(path)
		if err != nil {
			continue
		}
		if info, err := os.Stat(absPath); err == nil && info.IsDir() {
			return absPath
		}
	}

	return "configs"
}

// confDirFromArgs 解析启动参数中的 -c/--conf（与 kratos-bootstrap 同一个 flag；
// 该库的 flags 变量未导出，故自行解析）。兼容 "-c dir" 与 "-c=dir" 两种写法。
func confDirFromArgs(args []string) string {
	for i, a := range args {
		// 分离式写法：-c dir / --conf dir
		if (a == "-c" || a == "--conf") && i+1 < len(args) {
			return args[i+1]
		}
		// 等号式写法：-c=dir / --conf=dir
		for _, p := range []string{"-c=", "--conf="} {
			if strings.HasPrefix(a, p) {
				return strings.TrimPrefix(a, p)
			}
		}
	}
	return ""
}

// LoadConfigFile 从配置目录加载指定的 YAML 文件
func LoadConfigFile(filename string) ([]byte, error) {
	configDir := ResolveConfigDir()
	filePath := filepath.Join(configDir, filename)

	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, fmt.Errorf("read config file %q: %w", filePath, err)
	}
	return data, nil
}
