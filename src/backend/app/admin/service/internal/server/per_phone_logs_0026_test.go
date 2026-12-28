// 有权 HR 改手机号后，入口与结束日志不得出现号码明文或其编码变体。
package server_test

import (
	"bytes"
	"crypto/rand"
	"fmt"
	"log"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// TestPER0026PhoneChangeSafeLogs 有权 HR 改手机号成功后，入口与结束日志都不含新号码及其编码变体。
func TestPER0026PhoneChangeSafeLogs(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: phoneCatalog26})
	one := x.employ0037(t, formalApplicant0037{})
	old := x.current26(t, one.PersonID, "PHONE")
	read := object{"personId": fmt.Sprint(one.PersonID), "field": "PHONE"}
	perDirect(t, x.fixture, x.maker.User.UserID, "phone_edit")
	before := x.reader.call(t, profilePath26+"basis", read, 200)
	in := object{"personId": read["personId"], "requestId": rand.Text(), "basis": before["basis"], "region": "86", "phone": "139-0000-9988", "reason": "本人到店更新"}
	raw := phoneChangeLogs26(t, x, phoneChange26{in: in, old: old, works: []int64{one.ID}})
	// 号码原串、规范串及其编码变体均不得出现在日志里，失败信息也不回显变体。
	for _, marker := range []string{"139-0000-9988", "13900009988"} {
		for _, variant := range per0002Variants(marker) {
			require.False(t, strings.Contains(raw, variant), "日志命中号码变体")
		}
	}
}

// phoneChange26 一次改手机号的请求体、原版本和生效的工作范围。
type phoneChange26 struct {
	in    object             // 本次改手机号请求
	old   *ent.HcmPerProfile // 修改前的现行版本
	works []int64            // 采用本次修改的在职工作
}

// phoneChangeLogs26 截取改手机号全程的标准日志，返回原始文本供核对。
func phoneChangeLogs26(t *testing.T, x *formal0037, change phoneChange26) string {
	t.Helper()
	previous := log.Writer()
	var captured bytes.Buffer
	log.SetOutput(&captured)
	defer log.SetOutput(previous)
	x.changePhone26(t, change.in, change.old, change.works)
	return captured.String()
}
