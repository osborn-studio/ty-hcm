// 编制规则要填岗位名册原号。这个号在核对通过时才产生，查看规则时必须能看到，否则只能查库。
package server_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/directory"
)

// TestPERConfigPostNumber 已核对的岗位名册带出原号。其他规则没有这个号。
func TestPERConfigPostNumber(t *testing.T) {
	x := startFormal0037(t)
	post, err := x.checkerHR.ViewPolicy(t.Context(), directory.PolicyViewQuery{Kind: "APPROVAL", Key: "rule-POST"})
	require.NoError(t, err)
	require.NotNil(t, post.Current)
	require.Equal(t, x.post, post.Current.PostID)
	// 准备人要拿它填编制规则，所以准备人也能看到。
	post, err = x.maker.ViewPolicy(t.Context(), directory.PolicyViewQuery{Kind: "APPROVAL", Key: "rule-POST"})
	require.NoError(t, err)
	require.Equal(t, x.post, post.Current.PostID)
	seats, err := x.checkerHR.ViewPolicy(t.Context(), directory.PolicyViewQuery{Kind: "APPROVAL", Key: "rule-CAPACITY"})
	require.NoError(t, err)
	require.Zero(t, seats.Current.PostID)
}
