// 启动命令只允许服务启动和显式开发库初始化。
package main

import "testing"

// TestOptions 未知参数不能触发初始化。
func TestOptions(t *testing.T) {
	for _, a := range [][]string{{"setup"}, {"init-local", "extra"}} {
		if _, err := options(a); err == nil {
			t.Fatal("未知参数被接受")
		}
	}
	if init, err := options(nil); err != nil || init {
		t.Fatal("默认不应自动迁移")
	}
	if init, err := options([]string{"init-local"}); err != nil || !init {
		t.Fatal("未识别初始化命令")
	}
}
