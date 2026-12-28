// 正式服务仅在此处装配人事企业密钥。旧版独立服务与合成夹具不主动读取库外文件。
package server

import (
	"net/http"

	khttp "github.com/go-kratos/kratos/v2/transport/http"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/service"
)

// NewPersonnelHTTP 密封和资料仓储使用同一批凭据，缺正式用途守卫时仍停办读取。
func NewPersonnelHTTP(svc *service.Platform, db *ent.Client, keys *data.PersonnelKeys) *khttp.Server {
	svc.Database = db
	svc.Materials = func(tenant int64) data.SecretRepo {
		return data.SecretRepo{DB: db, Keys: keys.Tenant(tenant), Reviewers: directory.DispatchNameReviewers, Jobs: data.MaterialJobs{WithParts: data.PartLock(db)}}
	}
	return newHTTP(svc, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := perstore.WithEnterpriseVault(r.Context(), keys)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	})
}
