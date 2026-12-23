package data

import (
	"github.com/go-kratos/kratos/v2/config"
	"github.com/go-kratos/kratos/v2/config/file"
)

// QueDependenciesConfig 问卷模块外部依赖开关(构造期一次性注入,改 YAML 须重启)。
// act_dat_enabled:false(默认)时 ACT/DAT 模块未上线,QUE-09/10 锁定判定与使用情况降级。
type QueDependenciesConfig struct {
	ActDatEnabled bool
}

// LoadActDatEnabled 构造期从 data.yaml 读取 act_dat_enabled flag。
// 用 config.Value.Bool() 读取(kratos Scan 走 JSON,YAML bool 经 Value.Bool 正确解析,禁 yaml-tag struct)。
// 读取失败/文件缺失默认 false(fail-safe:ACT/DAT 未上线时 QUE 可独立交付)。
func LoadActDatEnabled(yamlPath string) bool {
	// 独立加载指定 yaml 文件(绕过 bootstrap 强类型 Scan 限制)
	cfgSrc := config.New(config.WithSource(file.NewSource(yamlPath)))
	// 加载配置内容
	if err := cfgSrc.Load(); err != nil {
		// 加载失败,默认 false
		return false
	}
	// 经 config.Value.Bool() 读取顶级 dependencies.act_dat_enabled
	enabled, err := cfgSrc.Value("dependencies.act_dat_enabled").Bool()
	if err != nil {
		// 读取失败,默认 false(fail-safe)
		return false
	}
	return enabled
}
