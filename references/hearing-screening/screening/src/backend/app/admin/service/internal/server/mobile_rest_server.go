package server

import (
	"github.com/go-kratos/kratos/v2/log"
	"github.com/go-kratos/kratos/v2/middleware"
	"github.com/go-kratos/kratos/v2/middleware/logging"
	"github.com/go-kratos/kratos/v2/middleware/recovery"
	"github.com/go-kratos/kratos/v2/middleware/selector"
	kratosHttp "github.com/go-kratos/kratos/v2/transport/http"

	conf "github.com/tx7do/kratos-bootstrap/api/gen/go/conf/v1"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	"github.com/tx7do/kratos-bootstrap/rpc"

	mobileV1 "go-wind-admin/api/gen/go/mobile/service/v1"

	"go-wind-admin/app/admin/service/internal/service/mobile"
	"go-wind-admin/pkg/middleware/auth"
)

// MobileHTTPServer 移动端 HTTP 服务器
type MobileHTTPServer struct {
	*kratosHttp.Server
}

// NewMobileRestServer 创建移动端 REST 服务器
func NewMobileRestServer(
	ctx *bootstrap.Context,
	accessTokenChecker auth.AccessTokenChecker,
	mobileWechatAuthService *mobile.MobileWechatAuthService,
	surveyService *mobile.SurveyService,
	subjectService *mobile.SubjectService,
	storeService *mobile.StoreService,
	folMobileService *mobile.FolMobileService,
) (*MobileHTTPServer, error) {
	cfg := ctx.GetConfig()
	if cfg == nil || cfg.Server == nil || cfg.Server.Rest == nil {
		return nil, nil
	}

	// 克隆配置并覆盖端口为 7790
	mobileCfg := &conf.Bootstrap{
		Server: &conf.Server{
			Rest: &conf.Server_REST{
				Addr:          ":7790",
				Timeout:       cfg.Server.Rest.Timeout,
				EnableSwagger: cfg.Server.Rest.EnableSwagger,
				EnablePprof:   cfg.Server.Rest.EnablePprof,
				Cors:          cfg.Server.Rest.Cors,
				Middleware:    cfg.Server.Rest.Middleware,
			},
		},
	}

	var ms []middleware.Middleware
	ms = append(ms, recovery.Recovery())
	ms = append(ms, logging.Server(ctx.GetLogger()))

	if !isAuthEnabled() {
		log.Warnf("DEV AUTH BYPASS enabled — do NOT use in production!")
		ms = append(ms, devAuthMiddleware())
	} else {
		// 认证白名单：登录端点无需 JWT
		rpc.AddWhiteList(
			mobileV1.OperationMobileWechatAuthWechatLogin,
			mobileV1.OperationMobileWechatAuthWechatLoginManual,
			mobileV1.OperationMobileWechatAuthRefreshToken,
		)

		ms = append(ms, selector.Server(
			auth.Server(
				auth.WithAccessTokenChecker(accessTokenChecker),
				auth.WithInjectMetadata(false),
				auth.WithInjectEnt(true),
			),
		).
			Match(rpc.NewRestWhiteListMatcher()).
			Build(),
		)
	}

	srv, err := rpc.CreateRestServer(mobileCfg, ms...)
	if err != nil {
		return nil, err
	}

	mobileV1.RegisterMobileWechatAuthHTTPServer(srv, mobileWechatAuthService)
	// survey 6 端点(全部强制 JWT,不加白名单——由既有 selector 白名单中间件统一拦截)
	mobileV1.RegisterSurveyHTTPServer(srv, surveyService)
	// MINI-HOME: 受试者记录 + 门店信息（全部强制 JWT）
	mobileV1.RegisterMobileSubjectHTTPServer(srv, subjectService)
	mobileV1.RegisterMobileStoreHTTPServer(srv, storeService)
	// FOL C 端回访结果下发（/api/v1/followup/*，M1 核销码 + M2 门店/券预留）
	mobileV1.RegisterFollowUpHTTPServer(srv, folMobileService)

	log.Infof("mobile REST server registered on :7790")
	return &MobileHTTPServer{Server: srv}, nil
}
