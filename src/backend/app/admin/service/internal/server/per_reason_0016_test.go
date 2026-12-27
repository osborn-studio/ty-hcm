// 仅在用例内装配合成的企业资料密封设施，不读写任何密钥文件。
package server_test

import (
	"crypto/rand"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"net/http"
	"testing"
)

// reasonVault0016 无密钥文件，随机值只存在于当前测试的内存中。
func reasonVault0016(t *testing.T, f *fixture) {
	t.Helper()
	k := per.EnvelopeKeys{Tenant: 1, Version: 1}
	rand.Read(k.SealKey[:])
	rand.Read(k.MatchKey[:])
	k.SealCheck, k.MatchCheck = k.Checks()
	v, err := per.NewEnvelope(k)
	ensure(t, err)
	next := f.http
	f.http = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(perstore.WithPersonnelVault(r.Context(), v)))
	})
}
