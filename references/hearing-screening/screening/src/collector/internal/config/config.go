// Package config 采集器配置加载：读取 YAML、填充默认值并校验必填项。
package config

import (
	"fmt"
	"os"

	"gopkg.in/yaml.v3"
)

// Config 采集器配置。除四个必填项外均有默认值。
type Config struct {
	ServerBaseURL       string   `yaml:"serverBaseUrl"`       // 服务端地址，必填
	APIKey              string   `yaml:"apiKey"`              // 设备 API Key，必填
	DeviceName          string   `yaml:"deviceName"`          // 设备名（仅用于日志，服务端以 Key 归属为准），必填
	WatchDir            string   `yaml:"watchDir"`            // OTOsuite 共享保存目录，必填
	IncludeExts         []string `yaml:"includeExts"`         // 采集扩展名，默认 [.gnd .xml]
	ScanIntervalSeconds int      `yaml:"scanIntervalSeconds"` // 扫描间隔，默认 60
	StableSeconds       int      `yaml:"stableSeconds"`       // 文件修改后静置秒数，默认 30
	MaxFileSizeMB       int64    `yaml:"maxFileSizeMb"`       // 单文件上限，默认 50
	LedgerPath          string   `yaml:"ledgerPath"`          // 台账文件路径，默认 ledger.json
	LogPath             string   `yaml:"logPath"`             // 日志文件路径，默认 collector.log
	LockPort            int      `yaml:"lockPort"`            // 单实例锁端口，默认 47831
}

// Load 读取并解析配置文件：可选项填默认值，必填项缺失报错。
func Load(path string) (*Config, error) {
	// 读取配置文件内容
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("读取配置文件失败: %w", err)
	}
	// 解析 YAML
	cfg := &Config{}
	if err := yaml.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("解析配置文件失败: %w", err)
	}
	// 可选项填充默认值
	if len(cfg.IncludeExts) == 0 {
		cfg.IncludeExts = []string{".gnd", ".xml"}
	}
	if cfg.ScanIntervalSeconds <= 0 {
		cfg.ScanIntervalSeconds = 60
	}
	if cfg.StableSeconds <= 0 {
		cfg.StableSeconds = 30
	}
	if cfg.MaxFileSizeMB <= 0 {
		cfg.MaxFileSizeMB = 50
	}
	if cfg.LedgerPath == "" {
		cfg.LedgerPath = "ledger.json"
	}
	if cfg.LogPath == "" {
		cfg.LogPath = "collector.log"
	}
	if cfg.LockPort <= 0 {
		cfg.LockPort = 47831
	}
	// 必填项校验
	if cfg.ServerBaseURL == "" || cfg.APIKey == "" || cfg.DeviceName == "" || cfg.WatchDir == "" {
		return nil, fmt.Errorf("serverBaseUrl/apiKey/deviceName/watchDir 为必填项")
	}
	return cfg, nil
}
