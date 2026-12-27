// 前端可区分缺资料和缺权限，均不得显示具体员工或联系方式。
package service

import (
	"go-wind-admin/app/admin/service/internal/directory"
	"strings"
	"testing"
)

// TestPER0064PhoneStatus 缩减列集或范围后再提交，不能把缺号说成撤权。
func TestPER0064PhoneStatus(t *testing.T) {
	absent := personnelStatus(directory.ErrDailyPhoneMissing)
	denied := personnelStatus(directory.ErrDailyPhoneScope)
	if absent.Code != 409 || denied.Code != 403 || absent.Message == denied.Message {
		t.Fatal("缺号与缺权混淆")
	}
	for _, message := range []string{absent.Message, denied.Message} {
		if !strings.Contains(message, "取消手机号列") || !strings.Contains(message, "缩小范围") {
			t.Fatal("缺少操作提示")
		}
	}
}
