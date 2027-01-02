// 停机分两段限时：先等在办请求，再等在办的导出和导入。部署的停止等待要比两段之和更长。
package main

import (
	"context"
	"log"
	"time"

	"github.com/go-kratos/kratos/v2"
	"go-wind-admin/app/admin/service/internal/startstage"
)

const (
	// stopRequests 单个请求最长 10 秒，多留 2 秒写完应答，到时强制断开。
	stopRequests = 12 * time.Second
	// stopJobs 请求结束后再等导出和导入，没等到的留着租约，重启后再查进度时处理。
	stopJobs = 10 * time.Second
)

// runServer 打开端口并提供服务，收到停机信号后依次等待请求和在办任务。
func runServer(bundle serverBundle, wait func(context.Context) error) error {
	// 先打开端口，地址写错或被占用时能和其他服务错误分开。
	if _, err := bundle.Server.Endpoint(); err != nil {
		return startstage.Mark(startstage.Listen, err)
	}
	app := kratos.New(kratos.Name("hcm.admin"), kratos.Server(bundle.Server), kratos.StopTimeout(stopRequests))
	err := app.Run()
	finishJobs(wait)
	return err
}

// finishJobs 没等到不算失败，只记固定代号，不打断任务。
func finishJobs(wait func(context.Context) error) {
	ctx, cancel := context.WithTimeout(context.Background(), stopJobs)
	defer cancel()
	if wait(ctx) != nil {
		log.Print("PLAT_STOP_JOBS_PENDING 仍有导出或导入没有办完，重启后请再查进度")
	}
}
