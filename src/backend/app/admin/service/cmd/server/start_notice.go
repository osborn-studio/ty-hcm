// 服务仍在运行、但有功能没办成时的提示。只写固定代号，不带连接信息和文件路径。
package main

import (
	"context"
	"errors"
	"log"
	"os"

	"go-wind-admin/app/admin/service/internal/data"
)

// logRoundFailure 记录后台任务单轮失败。数据库错误的原文会带主机和账号，所以只写错误类型。
func logRoundFailure(code string, err error) {
	// 退出触发的取消不算失败，其余失败留待下一轮重试。
	if err == nil || errors.Is(err, context.Canceled) {
		return
	}
	log.Printf("%s_FAILED %T", code, err)
}

// warnPersonnelKeys 登记了密钥文件却不能用时提示。服务照常启动，只有需要加密的资料不能办理。
func warnPersonnelKeys() {
	path := os.Getenv("PLAT_PER_KEYS_FILE")
	if path == "" {
		return
	}
	// 这里只验一次能不能用，读到的密钥不保留。
	if _, err := data.LoadPersonnelKeys(path); err != nil {
		log.Print("PER_KEYS_REJECTED 密钥文件不能用，需要加密的资料暂时不能办理，请检查 PLAT_PER_KEYS_FILE 的位置、权限和内容")
	}
}
