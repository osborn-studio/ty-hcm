package server

import (
	"context"
	"encoding/json"
	stdhttp "net/http"

	"github.com/go-kratos/kratos/v2/errors"
	"github.com/go-kratos/kratos/v2/transport/http"

	"go-wind-admin/app/admin/service/internal/service"
)

// registerVerificationLookupHandler 注册核销反查路由（按核销码查受试者信息，门店核销确认页消费）。
func registerVerificationLookupHandler(srv *http.Server, svc *service.VerificationService) {
	r := srv.Route("/")
	r.GET("admin/v1/verifications/subjects/by-verify-code/{verify_code}", _VerificationService_LookupSubjectByVerifyCode(svc))
}

func _VerificationService_LookupSubjectByVerifyCode(svc *service.VerificationService) func(ctx http.Context) error {
	return func(ctx http.Context) error {
		http.SetOperation(ctx, "/admin.service.v1.VerificationService/LookupSubjectByVerifyCode")

		var req struct {
			VerifyCode string `json:"verify_code"`
		}
		if err := ctx.BindVars(&req); err != nil {
			return errors.BadRequest("INVALID_PARAM", "路径参数错误")
		}
		if req.VerifyCode == "" {
			return errors.BadRequest("INVALID_PARAM", "核销码不能为空")
		}

		// 走中间件链（JWT + RBAC 审计）
		h := ctx.Middleware(func(c context.Context, r interface{}) (interface{}, error) {
			return svc.LookupSubjectByVerifyCode(c, req.VerifyCode)
		})
		out, err := h(ctx, &req)
		if err != nil {
			return err
		}

		// 直接写 JSON 响应（Kratos 标准包装仅适用于 proto 生成类型）
		rw := ctx.Response()
		rw.Header().Set("Content-Type", "application/json")
		rw.WriteHeader(stdhttp.StatusOK)
		return json.NewEncoder(rw).Encode(out)
	}
}
