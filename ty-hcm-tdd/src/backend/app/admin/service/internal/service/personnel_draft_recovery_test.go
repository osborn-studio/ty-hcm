// 异常不得穿透到打印整个请求的通用恢复层。
package service

import (
	kerr "github.com/go-kratos/kratos/v2/errors"
	"strings"
	"testing"
)

// TestPERDraftRecovery 依赖异常仅产生内部分类、空结果和跟踪号。
func TestPERDraftRecovery(t *testing.T) {
	invoke := func() (value *string, err error) {
		defer protectDraft(&value, &err)
		private := "合成原件内容"
		value = &private
		panic(private)
	}
	out, err := invoke()
	if out != nil || err == nil || kerr.FromError(err).Code != 503 || strings.Contains(err.Error(), "合成原件内容") {
		t.Fatal("异常泄露材料或返回部分内容")
	}
}
