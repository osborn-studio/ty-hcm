// 设备文件采集器入口：kardianos/service 封装 Windows 服务，
// 子命令 install/uninstall/start/stop 管理服务，无子命令时前台运行；
// 本机回环端口锁保证单实例。
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"time"

	"github.com/kardianos/service"

	"holo-auri-collector/internal/collector"
	"holo-auri-collector/internal/config"
	"holo-auri-collector/internal/ledger"
	"holo-auri-collector/internal/uploader"
)

// program 服务生命周期实现
type program struct {
	cfg    *config.Config     // 采集配置
	logger *log.Logger        // 文件+控制台双写日志
	cancel context.CancelFunc // 采集循环取消函数
	locker net.Listener       // 单实例锁（回环端口占用）
}

// Start 服务启动：抢占单实例锁 → 打开台账 → 启动采集循环
func (p *program) Start(_ service.Service) error {
	// 单实例锁：占用本机回环端口，重复启动直接失败
	l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", p.cfg.LockPort))
	if err != nil {
		return fmt.Errorf("采集器已在运行（锁端口 %d 被占用）: %w", p.cfg.LockPort, err)
	}
	p.locker = l

	// 打开台账（损坏时已在 ledger.Open 内备份重建，不阻塞启动）
	led, err := ledger.Open(p.cfg.LedgerPath)
	if err != nil {
		return err
	}
	up := uploader.New(p.cfg.ServerBaseURL, p.cfg.APIKey, 60*time.Second)
	c := collector.New(p.cfg, led, up, p.logger)

	// 后台启动采集循环
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel = cancel
	go c.Run(ctx)
	return nil
}

// Stop 服务停止：取消采集循环并释放单实例锁
func (p *program) Stop(_ service.Service) error {
	if p.cancel != nil {
		p.cancel()
	}
	if p.locker != nil {
		_ = p.locker.Close()
	}
	return nil
}

func main() {
	cfgPath := flag.String("c", "config.yaml", "配置文件路径")
	flag.Parse()

	// 相对路径基于 exe 所在目录解析，保证 Windows 服务工作目录差异下行为一致
	absCfg := *cfgPath
	if !filepath.IsAbs(absCfg) {
		exe, err := os.Executable()
		if err != nil {
			log.Fatalf("获取可执行文件路径失败: %v", err)
		}
		absCfg = filepath.Join(filepath.Dir(exe), absCfg)
	}
	// 加载配置
	cfg, err := config.Load(absCfg)
	if err != nil {
		log.Fatalf("加载配置失败: %v", err)
	}
	// 台账/日志相对路径同样锚定配置文件目录
	if !filepath.IsAbs(cfg.LedgerPath) {
		cfg.LedgerPath = filepath.Join(filepath.Dir(absCfg), cfg.LedgerPath)
	}
	if !filepath.IsAbs(cfg.LogPath) {
		cfg.LogPath = filepath.Join(filepath.Dir(absCfg), cfg.LogPath)
	}

	// 日志双写：控制台（前台联调）+ 本地文件（服务运行）
	logFile, err := os.OpenFile(cfg.LogPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		log.Fatalf("打开日志文件失败: %v", err)
	}
	logger := log.New(io.MultiWriter(os.Stdout, logFile), "", log.LstdFlags)

	// Windows 服务定义：安装时固化绝对配置路径为服务参数
	svcConfig := &service.Config{
		Name:        "HoloAuriCollector",
		DisplayName: "Holo Auri 设备文件采集器",
		Description: "定时采集 OTOsuite 共享目录设备文件并上传服务端",
		Arguments:   []string{"-c", absCfg},
	}
	prg := &program{cfg: cfg, logger: logger}
	svc, err := service.New(prg, svcConfig)
	if err != nil {
		log.Fatalf("创建服务失败: %v", err)
	}

	// 有子命令时执行服务管理动作后退出
	if len(flag.Args()) > 0 {
		// install / uninstall / start / stop
		if err := service.Control(svc, flag.Args()[0]); err != nil {
			log.Fatalf("服务控制命令 %s 失败: %v", flag.Args()[0], err)
		}
		fmt.Printf("服务命令 %s 执行成功\n", flag.Args()[0])
		return
	}
	// 无子命令：前台/服务方式运行采集循环
	if err := svc.Run(); err != nil {
		logger.Printf("[ERROR] 服务运行失败: %v", err)
		os.Exit(1)
	}
}
