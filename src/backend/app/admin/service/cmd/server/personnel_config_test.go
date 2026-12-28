// 配置命令只接受受控文件和管道身份，不接受命令行载荷。
package main

import (
	"context"
	"testing"
)

// TestPERConfigOptions 保留配置命令并拒绝把业务内容或口令放进参数。
func TestPERConfigOptions(t *testing.T) {
	for _, args := range [][]string{{"personnel-config"}, {"personnel-config", "password"}, {"personnel-config", "{}"}} {
		_, err := options(args)
		// 只有无附加参数的配置命令可进入文件读取阶段。
		if (err == nil) != (len(args) == 1) {
			t.Fatalf("参数数量 %d 的判定错误", len(args))
		}
	}
}

// TestPERConfigEntryGuard 未提供受控配置文件和身份时不触碰数据库。
func TestPERConfigEntryGuard(t *testing.T) {
	t.Setenv("PLAT_PER_CONFIG_FILE", "")
	if err := configurePersonnel(context.Background(), nil); err == nil {
		t.Fatal("无配置文件仍执行配置命令")
	}
}
