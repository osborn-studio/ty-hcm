// 持久安装的受控回执独立于运行日志，禁止覆盖历史记录或写入签名、账号及密钥。
package localdb

import (
	"context"
	"encoding/json"
	"errors"
	"go-wind-admin/app/admin/service/internal/data/migrations"
	"os"
	"path/filepath"
)

// perReceipt 记录实际结构及企业水位，不保存清单原文。
type perReceipt struct {
	migrations.PERInventory        // 实测目录、企业账面摘要和水位
	Version                 string // 签发目标
	Verified                bool   // 安装和回读是否共同通过
}

var errReceipt = errors.New("安装记录不可用，保持隔离")

// prepareRecorded 登记路径由部署入口独立提供，仅创建新的专用文件。
func (d *Database) prepareRecorded(ctx context.Context, p migrations.PERPermit, create func() error) error {
	path := os.Getenv("PLAT_PER_RECEIPT")
	if !filepath.IsAbs(path) {
		return errReceipt
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return errReceipt
	}
	// 失败也要回读和记录实际目录，写入异常禁止继续启动。
	applied := migrations.PreparePER(ctx, d.db, p, create)
	inv, read := d.PERInventory(ctx)
	verified := applied == nil && read == nil && inv.Stage == p.Fence.Version && inv.Fingerprint == p.Installed
	return recordPERResult(f, inv, p.Fence.Version, verified)
}

// recordPERResult 写入、同步与关闭任一失败都不能认定完成。
func recordPERResult(f *os.File, inv migrations.PERInventory, version string, verified bool) error {
	if inv.Tenants == nil {
		inv.Tenants = []migrations.PERTenantInventory{}
	}
	receipt := perReceipt{PERInventory: inv, Version: version, Verified: verified}
	if errors.Join(json.NewEncoder(f).Encode(receipt), f.Sync(), f.Close()) != nil || !verified {
		return errReceipt
	}
	return nil
}
