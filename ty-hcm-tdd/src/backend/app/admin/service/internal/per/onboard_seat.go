// 末席竞争与同源重放的纯判定：由调用方在企业锁内查到占用后使用，不读写数据库。
package per

import (
	"fmt"
	"strings"

	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// 占用判定的三种结果。
const (
	seatCreate  = "CREATE"  // 单位空闲，直接建立实占。
	seatConvert = "CONVERT" // 本修订的预占转为实占。
	seatReplay  = "REPLAY"  // 本修订已实占，重放既有结果。
)

// OnboardSeat 是入职办理对一个批准单位的占用或申请；同企业内按单位及期间互斥。
type OnboardSeat struct {
	Unit     string // 批准名额中的可占单位。
	Source   string // 入职来源的企业级标识，同源重放据此识别。
	Segment  string // 服务端预留段号。
	Revision int64  // 预占或申请占用的原修订。
}

// Transition 判定本次办理的处置：existing 是同企业查到的占用，state 是它的状态，reserved 表示当前政策要求预占。
// 单位空闲且无需预占返回 CREATE，本修订的预占在须预占时返回 CONVERT，本修订已实占返回 REPLAY，其余一律拒绝。
func (s OnboardSeat) Transition(existing OnboardSeat, state string, reserved bool) (string, error) {
	if err := s.check(); err != nil {
		return "", err
	}
	// 没有占用行时只看状态和是否要求预占。
	if existing == (OnboardSeat{}) {
		return s.free(state, reserved)
	}
	return s.occupied(existing, state, reserved)
}

// free 处理单位空闲：带状态即不可信；要求预占的政策下不能跳过预占直接占用。
func (s OnboardSeat) free(state string, reserved bool) (string, error) {
	if state != "" {
		return "", fmt.Errorf("%w：没有占用行却带有状态", orgfacts.ErrInvalid)
	}
	if reserved {
		return "", fmt.Errorf("%w：当前政策要求预占，但该单位没有本修订的预占", orgfacts.ErrMissing)
	}
	return seatCreate, nil
}

// occupied 处理已有占用：只有本修订的完整匹配才能转实或重放，其余都是竞争。
func (s OnboardSeat) occupied(existing OnboardSeat, state string, reserved bool) (string, error) {
	if err := existing.check(); err != nil {
		return "", err
	}
	if state != "HELD" && state != "USED" && state != "RELEASED" {
		return "", fmt.Errorf("%w：占用行没有有效状态", orgfacts.ErrInvalid)
	}
	if existing != s {
		return "", fmt.Errorf("%w：该单位已被其他来源或段号占用", orgfacts.ErrConflict)
	}
	return ownSeat(state, reserved)
}

// ownSeat 判定本修订自己的占用行：预占转实，实占重放，已释放不能再办。
func ownSeat(state string, reserved bool) (string, error) {
	switch state {
	case "HELD":
		// 预占只在政策仍要求预占时转为实占。
		if !reserved {
			return "", fmt.Errorf("%w：已有预占但当前政策不要求预占", orgfacts.ErrConflict)
		}
		return seatConvert, nil
	case "USED":
		return seatReplay, nil
	}
	return "", fmt.Errorf("%w：本修订在该单位的占用已释放", orgfacts.ErrConflict)
}

// check 要求单位、来源、段号和修订齐全，键不能只含空白或带首尾空白。
func (s OnboardSeat) check() error {
	if !seatKey(s.Unit) || !seatKey(s.Source) || !seatKey(s.Segment) || s.Revision < 1 {
		return fmt.Errorf("%w：占用的单位、来源、段号或修订缺失", orgfacts.ErrInvalid)
	}
	return nil
}

// seatKey 判断稳定键是否非空且不带首尾空白，避免同一个键因空白被当作不同键。
func seatKey(key string) bool {
	return key != "" && strings.TrimSpace(key) == key
}
