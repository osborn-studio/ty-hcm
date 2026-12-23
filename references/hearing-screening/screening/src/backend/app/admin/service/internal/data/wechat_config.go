package data

import (
	"github.com/go-kratos/kratos/v2/log"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	"gopkg.in/yaml.v3"
)

// PlaceholderWechatAppID 未配置时的占位 AppID。
// 用它去调 code2Session，微信只回「40013 invalid appid」，根因完全不可见，
// 故在客户端侧提前拦截并给出可执行的错误文案。
const PlaceholderWechatAppID = ""

// WechatMiniConfig 微信小程序凭证配置
type WechatMiniConfig struct {
	AppID     string `json:"app_id" yaml:"app_id" mapstructure:"app_id"`
	AppSecret string `json:"app_secret" yaml:"app_secret" mapstructure:"app_secret"`
}

// NewWechatMiniConfig 从配置文件加载微信小程序配置
func NewWechatMiniConfig(ctx *bootstrap.Context) *WechatMiniConfig {
	cfg := &WechatMiniConfig{
		AppID:     PlaceholderWechatAppID,
		AppSecret: "",
	}

	data, err := LoadConfigFile("wechat.yaml")
	if err != nil {
		// 提到 Error：回落占位凭据会让后续微信登录全线失败，且报错指不到根因
		log.Errorf("WechatMiniConfig: 读取 wechat.yaml 失败(%v)，回落占位凭据，微信登录将不可用；"+
			"请确认启动参数 -c 指向的配置目录内存在 wechat.yaml", err)
		return cfg
	}

	var fileConfig struct {
		WechatMiniProgram *WechatMiniConfig `yaml:"wechat_miniprogram"`
	}
	if err := yaml.Unmarshal(data, &fileConfig); err != nil {
		log.Warnf("WechatMiniConfig: failed to parse config: %v", err)
		return cfg
	}

	if fileConfig.WechatMiniProgram != nil {
		if fileConfig.WechatMiniProgram.AppID != "" {
			cfg.AppID = fileConfig.WechatMiniProgram.AppID
		}
		if fileConfig.WechatMiniProgram.AppSecret != "" {
			cfg.AppSecret = fileConfig.WechatMiniProgram.AppSecret
		}
	}

	log.Infof("WechatMiniConfig: loaded, appID=%s", cfg.AppID)
	return cfg
}
