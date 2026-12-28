// 冻结窗口的分企业转换试算只读，只输出水位、摘要和差异分类。
package main

import (
	"context"
	"log"

	"go-wind-admin/app/admin/service/internal/data/migrations"
	"go-wind-admin/app/admin/service/internal/localdb"
)

// conversionTrialInput 是分企业只读试算的受控文件内容。
type conversionTrialInput struct {
	Username   string     `json:"username"`        // 平台登录名。
	BookID     int64      `json:"bookId,string"`   // 待核选账。
	RequestKey string     `json:"requestKey"`      // 本轮请求号。
	TenantID   int64      `json:"tenantId,string"` // 试算企业。
	Fence      fenceInput `json:"fence"`           // 冻结窗口和旧写者围栏。
}

// fenceInput 只包含围栏参数，不接受任何路径或凭据。
type fenceInput struct {
	Installer string   `json:"installer"`       // 独立安装身份。
	Retired   []string `json:"retired"`         // 已停写旧身份。
	Version   string   `json:"version"`         // 允许的安装版本。
	Frozen    bool     `json:"frozen"`          // 已阻断旧程序重启。
	InFlight  int64    `json:"inFlight,string"` // 未核清租约数。
}

// toFence 映射为既有迁移围栏，校验仍在 ReconcilePER 内执行。
func (f fenceInput) toFence() migrations.PERFence {
	return migrations.PERFence{Installer: f.Installer, Retired: f.Retired, Version: f.Version, Frozen: f.Frozen, InFlight: f.InFlight}
}

// operator 提取平台身份条件。
func (in conversionTrialInput) operator() maintOperator {
	return maintOperator{Username: in.Username, BookID: in.BookID, RequestKey: in.RequestKey}
}

// valid 拒绝缺少企业或请求号的输入，不把未知企业当空账。
func (in conversionTrialInput) valid() bool {
	return in.TenantID > 0 && maintRequestKey(in.RequestKey) && in.Username != "" && in.BookID > 0
}

// conversionTrial 正式入口只执行只读试算后退出，不启动 HTTP。
func conversionTrial(ctx context.Context, db *localdb.Database) error {
	return runConversionTrial(ctx, db, maintStdio())
}

// runConversionTrial 先核身份再调用既有 ReconcilePER，不写任何业务或历史。
func runConversionTrial(ctx context.Context, db *localdb.Database, io maintIO) error {
	log.Print("【人事-转换试算】请求={}")
	var in conversionTrialInput
	if db == nil || readMaintJSON(io.Env("PLAT_PER_TRIAL_FILE"), &in) != nil || !in.valid() {
		return errMaintInput
	}
	actor, err := maintLogin(ctx, db.Client, in.operator(), io)
	if err != nil || actor.TenantID != in.TenantID {
		return errMaintAuth
	}
	trial, err := migrations.ReconcilePER(ctx, db.MaintenanceSQL(), in.TenantID, in.Fence.toFence())
	if err != nil {
		return errMaintGate
	}
	return writeMaintJSON(io.Out, trial)
}
