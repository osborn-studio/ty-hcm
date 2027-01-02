// 启动代号只附在错误上，不改变原错误的判断和文字。
package startstage

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestStageMark 附上代号后仍能判断原错误，再包一层也能取回代号。
func TestStageMark(t *testing.T) {
	cause := errors.New("原因")
	err := Mark(DBMark, cause)
	require.ErrorIs(t, err, cause)
	require.Equal(t, cause.Error(), err.Error())
	require.Equal(t, DBMark, Of(err))
	require.Equal(t, DBMark, Of(fmt.Errorf("外层 %w", err)))
}

// TestStageMarkNil 没有错误时不能凭空产生一个失败。
func TestStageMarkNil(t *testing.T) {
	require.NoError(t, Mark(Config, nil))
}

// TestStageDefault 没有写明步骤的错误统一归为服务错误，不留空代号。
func TestStageDefault(t *testing.T) {
	require.Equal(t, Server, Of(errors.New("其他错误")))
}
