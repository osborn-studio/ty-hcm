// Package collector 采集主流程：扫描 → 哈希 → 台账去重 → 上传 → 记账的定时循环。
package collector

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"log"
	"os"
	"time"

	"holo-auri-collector/internal/config"
	"holo-auri-collector/internal/ledger"
	"holo-auri-collector/internal/scanner"
	"holo-auri-collector/internal/uploader"
)

// Collector 采集器：聚合配置/台账/上传客户端，驱动定时采集
type Collector struct {
	cfg    *config.Config     // 采集配置
	ledger *ledger.Ledger     // 本地去重台账
	up     *uploader.Uploader // 上传客户端
	logger *log.Logger        // 本地文件日志
}

// New 创建采集器
func New(cfg *config.Config, l *ledger.Ledger, u *uploader.Uploader, logger *log.Logger) *Collector {
	return &Collector{cfg: cfg, ledger: l, up: u, logger: logger}
}

// HashFile 流式计算文件 SHA-256（十六进制小写），即文件上传唯一标识。
func HashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	// 流式哈希，避免大文件整读内存
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Tick 执行一轮采集：扫描 → 哈希 → 台账去重 → 上传 → 记账。
// 单个文件失败只记日志不中断，留待下一轮重试（R7 失败不记账）。
func (c *Collector) Tick(ctx context.Context) {
	// 扫描候选文件（稳定窗 + 大小 + 扩展名过滤）
	candidates, oversized, err := scanner.Scan(
		c.cfg.WatchDir, c.cfg.IncludeExts,
		time.Duration(c.cfg.StableSeconds)*time.Second,
		c.cfg.MaxFileSizeMB*1024*1024, time.Now(),
	)
	if err != nil {
		c.logger.Printf("[ERROR] 扫描目录失败: %v", err)
		return
	}
	// 超限文件每轮告警（已知取舍，供现场运维发现后人工处置）
	for _, p := range oversized {
		c.logger.Printf("[WARN] 文件超过 %dMB 上限，跳过: %s", c.cfg.MaxFileSizeMB, p)
	}
	// 逐个候选文件：哈希 → 去重 → 上传 → 记账
	for _, cand := range candidates {
		if ctx.Err() != nil {
			return
		}
		hash, err := HashFile(cand.Path)
		if err != nil {
			c.logger.Printf("[ERROR] 计算哈希失败 %s: %v", cand.Path, err)
			continue
		}
		// 台账已有该哈希，本轮跳过
		if c.ledger.Has(hash) {
			continue
		}
		// 上传（含 duplicated=true 均视为成功）
		res, err := c.up.Upload(ctx, cand.Path, hash, cand.ModTime)
		if err != nil {
			c.logger.Printf("[ERROR] 上传失败 %s: %v", cand.Path, err)
			continue
		}
		// 上传成功才记账，失败留待下轮重试
		if err := c.ledger.MarkUploaded(hash, cand.Path); err != nil {
			c.logger.Printf("[ERROR] 记账失败 %s: %v", cand.Path, err)
			continue
		}
		c.logger.Printf("[INFO] 上传成功 %s fileId=%d duplicated=%v", cand.Path, res.FileID, res.Duplicated)
	}
}

// Run 常驻循环：启动立即执行一轮，之后按配置间隔定时执行，ctx 取消后退出。
func (c *Collector) Run(ctx context.Context) {
	c.logger.Printf("[INFO] 采集器启动 device=%s watchDir=%s interval=%ds",
		c.cfg.DeviceName, c.cfg.WatchDir, c.cfg.ScanIntervalSeconds)
	// 启动立即执行一轮
	c.Tick(ctx)
	// 按间隔定时执行
	ticker := time.NewTicker(time.Duration(c.cfg.ScanIntervalSeconds) * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			c.logger.Printf("[INFO] 采集器退出")
			return
		case <-ticker.C:
			c.Tick(ctx)
		}
	}
}
