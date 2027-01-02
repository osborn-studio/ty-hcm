// 服务仍在运行、但有功能没办成时的提示。只写固定代号，不带连接信息和文件路径。
package main

import (
	"context"
	"errors"
	"log"
	"os"

	"go-wind-admin/app/admin/service/internal/cleanup"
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

// businessFiles 登记后就必须存在的业务资料文件。少了任何一份，用到它的页面会报错、打不开或没有内容。
var businessFiles = []string{"PLAT_SCOPE_CATALOG_FILE", "PLAT_GRANT_BASIS_FILE", "PLAT_VERIFIED_PEOPLE_FILE", "PLAT_ROLE_TEMPLATE_FILE",
	"PLAT_BOOK_APPROVAL_FILE", "PLAT_ORG_APPROVAL_FILE", "PLAT_FLOW_SOURCE_FILE", "PLAT_ACCESS_CASE_FILE"}

// warnBusinessFiles 登记了业务资料文件却打不开时，逐项写明。服务照常启动，读文件时的检查不变。
func warnBusinessFiles() {
	for _, name := range businessFiles {
		path := os.Getenv(name)
		if path == "" {
			continue
		}
		// 只看能不能打开，内容由各处使用时核对。
		file, err := os.Open(path)
		if err != nil {
			log.Printf("CONFIG_FILE_MISSING %s 指定的文件不存在或打不开，用到它的页面会报错或没有内容。暂时没有内容就放一份空清单 []", name)
			continue
		}
		cleanup.Finish(file.Close)
	}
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
