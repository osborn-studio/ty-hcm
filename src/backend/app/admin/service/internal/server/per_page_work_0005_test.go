// 姓名核对使用当前登录人的真实授权验证。
package server_test

import (
	"fmt"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/directory"
	"testing"
)

// TestPERPage0005NameSides 同名双方证件只交付给可核对本候选的当前处理人。
func TestPERPage0005NameSides(t *testing.T) {
	x := startNameFormal0037(t)
	x.store.Reviewers = directory.DispatchNameReviewers
	x.employ0037(t, formalApplicant0037{Name: "合成核对双方"})
	x.prepareApplicant0037(t, formalApplicant0037{Name: "合成核对双方"})
	d := x.register0037(t)
	x.fill0037(t, d)
	r := pendingNameReview28(t, x, d)
	q := object{"reviewId": fmt.Sprint(r.ID)}
	x.reader.call(t, nameTaskPath, q, 403)
	// 未打开详情时不解封证件，详情也不随带未获准的手机。
	row := x.checker.call(t, nameTaskPath, q, 200)
	require.Equal(t, object{"name": "合成核对双方", "identity.number": document0037(2)}, row["subjectFields"])
	require.Equal(t, object{"name": "合成核对双方", "identity.number": document0037(1)}, row["candidateFields"])
	page := x.checker.call(t, "enterprise-personnel/names/tasks", object{}, 200)
	require.NotContains(t, page["items"].([]any)[0].(object), "candidateFields")
}
