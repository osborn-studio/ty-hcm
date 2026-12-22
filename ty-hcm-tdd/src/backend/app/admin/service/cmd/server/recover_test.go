// 显式本机恢复入口，不沿用首个管理员的默认环境。
package main

import (
	"crypto/rand"
	"testing"
	"time"
)

// TestRecoveryOptions 只允许独立的恢复命令。
func TestRecoveryOptions(t *testing.T) {
	// 恢复、初始化和启动三个入口互斥。
	if init, err := options([]string{"recover-admin"}); err != nil || init {
		t.Fatal("未提供独立的管理员恢复命令")
	}
	// 不接受命令行的其他参数。
	if _, err := options([]string{"recover-admin", "extra"}); err == nil {
		t.Fatal("恢复命令不能额外带参数")
	}
}

// recoveryEnv 所有关键参数均显式给出，不读取测试机环境。
func recoveryEnv(t *testing.T) {
	t.Helper()
	t.Setenv("PLAT_RECOVERY_TENANT_ID", "11")
	t.Setenv("PLAT_RECOVERY_BOOK_ID", "23")
	t.Setenv("PLAT_RECOVERY_USER_ID", "5")
	t.Setenv("PLAT_RECOVERY_PERSON_KEY", "person-a")
	t.Setenv("PLAT_RECOVERY_APPROVAL", rand.Text())
	t.Setenv("PLAT_RECOVERY_UNTIL", time.Now().UTC().Add(24*time.Hour).Format(time.RFC3339))
	t.Setenv("PLAT_RECOVERY_REQUEST_ID", rand.Text())
}

// TestRecoveryInput 企业、账套、账号、人员键、批准依据、截止时刻与请求键都必须显式给出。
func TestRecoveryInput(t *testing.T) {
	recoveryEnv(t)
	in, err := recoveryInput()
	// 不可根据已有初始化配置猜测目标或期限。
	if err != nil || in.TenantID != 11 || in.BookID != 23 || in.UserID != 5 || in.PersonKey != "person-a" {
		t.Fatal("未正确读取恢复身份")
	}
	t.Setenv("PLAT_APPROVAL", rand.Text())
	// 非规范数字、非法请求号、空白依据和本地无时区时间均不得通过。
	for key, value := range map[string]string{"TENANT_ID": "0", "BOOK_ID": "023", "USER_ID": "4294967296", "PERSON_KEY": " ",
		"APPROVAL": " ", "REQUEST_ID": "bad key", "UNTIL": "2028-11-05T12:34:56"} {
		t.Run(key, func(t *testing.T) {
			t.Setenv("PLAT_RECOVERY_"+key, value)
			if _, err := recoveryInput(); err == nil {
				t.Fatal("接受了不合规的恢复参数")
			}
		})
	}
}
