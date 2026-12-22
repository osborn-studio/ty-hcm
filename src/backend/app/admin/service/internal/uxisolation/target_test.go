// Package uxisolation 验证验收脚本的数据库目标隔离规则。
package uxisolation

import (
	"strings"
	"testing"
)

// TestOrgUXIsolationValidateTarget 验证用途、地址与库名必须精确匹配。
func TestOrgUXIsolationValidateTarget(t *testing.T) {
	tests := []struct {
		name    string
		raw     string
		purpose string
		wantErr bool
	}{
		{name: "演示目标", raw: "postgres://127.0.0.1:55489/plat_dev", purpose: "demo"},
		{name: "自动化目标及安全参数", raw: "postgres://127.0.0.1:55488/plat_test?sslmode=disable", purpose: "automation"},
		{name: "恢复目标允许普通用户信息", raw: "postgres://fixture:example-only@127.0.0.1:55490/plat_dev", purpose: "restore"},
		{name: "拒绝原候选端口", raw: "postgres://127.0.0.1:55482/plat_dev", purpose: "demo", wantErr: true},
		{name: "拒绝当前复现库", raw: "postgres://127.0.0.1:55488/plat_dev", purpose: "automation", wantErr: true},
		{name: "拒绝非精确协议", raw: "postgresql://127.0.0.1:55489/plat_dev", purpose: "demo", wantErr: true},
		{name: "拒绝非回环地址", raw: "postgres://localhost:55489/plat_dev", purpose: "demo", wantErr: true},
		{name: "拒绝省略端口", raw: "postgres://127.0.0.1/plat_dev", purpose: "demo", wantErr: true},
		{name: "拒绝用途端口错配", raw: "postgres://127.0.0.1:55488/plat_test", purpose: "demo", wantErr: true},
		{name: "拒绝用途库名错配", raw: "postgres://127.0.0.1:55489/plat_test", purpose: "demo", wantErr: true},
		{name: "拒绝未知用途", raw: "postgres://127.0.0.1:55489/plat_dev", purpose: "unknown", wantErr: true},
		{name: "拒绝转义路径", raw: "postgres://127.0.0.1:55489/%70lat_dev", purpose: "demo", wantErr: true},
		{name: "拒绝额外路径", raw: "postgres://127.0.0.1:55489/plat_dev/admin", purpose: "demo", wantErr: true},
		{name: "拒绝重复参数", raw: "postgres://127.0.0.1:55488/plat_test?sslmode=disable&sslmode=disable", purpose: "automation", wantErr: true},
		{name: "拒绝额外参数", raw: "postgres://127.0.0.1:55488/plat_test?sslmode=disable&application_name=acceptance", purpose: "automation", wantErr: true},
		{name: "拒绝其他参数值", raw: "postgres://127.0.0.1:55488/plat_test?sslmode=require", purpose: "automation", wantErr: true},
		{name: "拒绝片段", raw: "postgres://127.0.0.1:55489/plat_dev#target", purpose: "demo", wantErr: true},
		{name: "拒绝用户信息控制字符", raw: "postgres://fixture%0A:example-only@127.0.0.1:55490/plat_dev", purpose: "restore", wantErr: true},
		{name: "拒绝密码控制字符", raw: "postgres://fixture:example-only%00@127.0.0.1:55490/plat_dev", purpose: "restore", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateTarget(tt.raw, tt.purpose)
			if (err != nil) != tt.wantErr {
				t.Fatalf("ValidateTarget() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

// TestOrgUXIsolationErrorsHideCredentials 验证所有拒绝原因均不泄露凭据。
func TestOrgUXIsolationErrorsHideCredentials(t *testing.T) {
	const credential = "fixture-only-not-a-secret"
	raw := "postgres://demo:" + credential + "@127.0.0.1:55489/plat_dev?sslmode=require"
	err := ValidateTarget(raw, "demo")
	if err == nil {
		t.Fatal("ValidateTarget() 应拒绝额外参数")
	}
	if strings.Contains(err.Error(), credential) {
		t.Fatalf("错误信息泄露凭据：%v", err)
	}
}
