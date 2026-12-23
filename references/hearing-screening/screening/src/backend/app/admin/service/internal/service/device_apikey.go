package service

import (
	"os"
	"strings"
)

// DeviceAPIKeyStore 设备 API Key 白名单。
// Key 通过环境变量 DEVICE_API_KEYS 注入（格式：设备名:key;设备名:key），符合密钥不硬编码红线；
// 增删 Key 修改环境变量后重启服务生效。
type DeviceAPIKeyStore struct {
	keyToDevice map[string]string // key → 设备名
}

// NewDeviceAPIKeyStore 从环境变量装载设备 Key 白名单
func NewDeviceAPIKeyStore() *DeviceAPIKeyStore {
	return &DeviceAPIKeyStore{keyToDevice: parseDeviceAPIKeys(os.Getenv("DEVICE_API_KEYS"))}
}

// parseDeviceAPIKeys 解析 Key 配置串：空段/缺冒号/半空段一律忽略
func parseDeviceAPIKeys(raw string) map[string]string {
	m := map[string]string{}
	for _, seg := range strings.Split(raw, ";") {
		seg = strings.TrimSpace(seg)
		// 空段跳过
		if seg == "" {
			continue
		}
		// 无冒号或冒号在首尾的非法段跳过
		idx := strings.Index(seg, ":")
		if idx <= 0 || idx == len(seg)-1 {
			continue
		}
		device := strings.TrimSpace(seg[:idx])
		key := strings.TrimSpace(seg[idx+1:])
		if device == "" || key == "" {
			continue
		}
		m[key] = device
	}
	return m
}

// Verify 校验 API Key，返回其归属设备名
func (s *DeviceAPIKeyStore) Verify(key string) (deviceName string, ok bool) {
	if key == "" {
		return "", false
	}
	deviceName, ok = s.keyToDevice[key]
	return deviceName, ok
}
