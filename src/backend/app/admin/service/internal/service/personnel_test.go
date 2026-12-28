// 验证人员接口只返回稳定错误及跟踪编号，依赖报错不外泄。
package service

import (
	"errors"
	"strings"
	"testing"

	kerr "github.com/go-kratos/kratos/v2/errors"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/roles"
)

// TestPERAccessErrors 按客户端可处理的状态分类，保留依赖故障和越权的差异。
func TestPERAccessErrors(t *testing.T) {
	cases := map[error]int32{
		roles.ErrInvalid: 400, identity.ErrUnauthenticated: 401, identity.ErrBookForbidden: 403,
		roles.ErrForbidden: 403, roles.ErrNotFound: 404, roles.ErrConflict: 409,
		directory.ErrNameReviewersMissing: 409, directory.ErrLegacyDisabled: 409,
		errPERBusy: 429, identity.ErrBookUnavailable: 503, errors.New("salary attachment idCard"): 503,
	}
	// 对每个原因检查状态、可定位性及脱敏内容。
	for cause, status := range cases {
		e := kerr.FromError(personnelFailure(cause))
		if e.Code != status || e.Reason == "" || e.Metadata["traceId"] == "" {
			t.Fatalf("人员错误分类不正确，预期 %d，得到 %v", status, e)
		}
		if strings.Contains(e.Message, "salary") {
			t.Fatal("依赖明细泄露")
		}
	}
}

// TestPERAccessBusy 并发已满时应立即拒绝，释放后可以重新核验。
func TestPERAccessBusy(t *testing.T) {
	slots := make(chan struct{}, 1)
	if !takePersonnelSlot(slots) || takePersonnelSlot(slots) {
		t.Fatal("超出上限的请求未被拒绝")
	}
	<-slots
	if !takePersonnelSlot(slots) {
		t.Fatal("空闲后仍不可访问")
	}
}

// TestPERAccessRejectOverload 验证真实服务在入口即拒绝超额请求，不能继续读取身份依赖。
func TestPERAccessRejectOverload(t *testing.T) {
	for takePersonnelSlot(personnelSlots) {
		defer func() { <-personnelSlots }()
	}
	_, err := new(Platform).PersonnelCapabilities(t.Context(), nil)
	if got := kerr.FromError(err); got == nil || got.Code != 429 || got.Reason != "PER_BUSY" {
		t.Fatal("人员入口超额访问未返回限流状态")
	}
}
