// 本机运维命令互斥，恢复不复用引导时的授权参数。
package main

import (
	"errors"
	"os"
	"strconv"
	"time"

	"go-wind-admin/app/admin/service/internal/adminrecovery"
)

// options 区分是否初始化，只接受无参启动或一个已知运维命令。
func options(args []string) (bool, error) {
	// 空参数仅启动服务。
	if len(args) == 0 {
		return false, nil
	}
	// 每个命令只接受来自独立环境变量的参数。
	if len(args) == 1 && (args[0] == "init-local" || args[0] == "recover-admin" || args[0] == "recover-personnel-purge" || args[0] == "personnel-config" ||
		args[0] == "per-conversion-trial" || args[0] == "per-conversion-transfer" ||
		args[0] == "per-key-reseal" || args[0] == "per-key-retire" || purgeCommand(args[0])) {
		return args[0] == "init-local", nil
	}
	return false, errors.New("只支持 init-local、recover-admin、recover-personnel-purge、personnel-config、受控维护命令或无参数启动")
}

// recoveryInput 未获批准时不可使用初始化配置兜底。
func recoveryInput() (adminrecovery.Input, error) {
	in := adminrecovery.Input{
		TenantID: uint32(recoveryID("TENANT_ID", 32)), BookID: int64(recoveryID("BOOK_ID", 63)),
		UserID: uint32(recoveryID("USER_ID", 32)), PersonKey: os.Getenv("PLAT_RECOVERY_PERSON_KEY"),
		Approval: os.Getenv("PLAT_RECOVERY_APPROVAL"), RequestID: os.Getenv("PLAT_RECOVERY_REQUEST_ID"),
	}
	until, err := time.Parse(time.RFC3339, os.Getenv("PLAT_RECOVERY_UNTIL"))
	// 只接受有明确时区的截止时刻。
	if err != nil {
		return in, adminrecovery.ErrInvalid
	}
	in.Until = until.UTC()
	return in, in.Validate()
}

// recoveryID 限定为规范的正整数，溢出或不规范时交由统一校验拒绝。
func recoveryID(name string, bits int) uint64 {
	raw := os.Getenv("PLAT_RECOVERY_" + name)
	id, err := strconv.ParseUint(raw, 10, bits)
	// 不接受前导零和符号。
	if err != nil || strconv.FormatUint(id, 10) != raw {
		return 0
	}
	return id
}
