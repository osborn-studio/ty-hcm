package main

import (
	"context"
	nethttp "net/http"
	"time"

	"github.com/go-kratos/kratos/v2"

	conf "github.com/tx7do/kratos-bootstrap/api/gen/go/conf/v1"
	"github.com/tx7do/kratos-bootstrap/bootstrap"

	"go-wind-admin/app/admin/service/internal/server"
	"go-wind-admin/pkg/serviceid"
)

var version = "1.0.0"

func newMobileApp(
	ctx *bootstrap.Context,
	mobileServer *server.MobileHTTPServer,
) *kratos.App {
	return bootstrap.NewApp(ctx, mobileServer.Server)
}

func main() {
	shanghai, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		panic(err)
	}
	time.Local = shanghai

	// P1-6：清空 net/http DefaultServeMux，移除 net/http/pprof（被 kratos-bootstrap 导入）init 注册的
	// /debug/pprof/* 处理器，防止 kratos router.NotFoundHandler=DefaultServeMux 的回落把标准 pprof 暴露到业务端口。
	nethttp.DefaultServeMux = nethttp.NewServeMux()

	ctx := bootstrap.NewContext(
		context.Background(),
		&conf.AppInfo{
			Project: serviceid.ProjectName,
			AppId:   serviceid.MobileService,
			Version: version,
		},
	)
	if err := bootstrap.RunApp(ctx, initMobileApp); err != nil {
		panic(err)
	}
}
