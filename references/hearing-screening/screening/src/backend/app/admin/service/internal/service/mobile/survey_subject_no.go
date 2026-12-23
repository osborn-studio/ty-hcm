package mobile

import (
	"crypto/rand"
	"fmt"
	"math/big"
)

// subjectNoPattern HS 受试者号正则 ^HS-\d{8}$(对齐原型 checkin.html HS-xxxxxxxx + DEV-04 兼容)。
const subjectNoPattern = `^HS-\d{8}$`

// generateSubjectNo 生成 HS 受试者号:HS- + 8 位 crypto/rand 数字。
// 10^8 编码空间,现场单场次(~10^4)生日碰撞概率<0.5%;
// DB 唯一索引 idx_sys_dat_subjects_subject_no 兜底 + 调用方冲突重试≤3(见 CheckIn)。
func generateSubjectNo() (string, error) {
	const digits = "0123456789"
	// 每位独立取 0-9(避免模偏),共 8 位
	buf := make([]byte, 8)
	for i := 0; i < 8; i++ {
		n, err := rand.Int(rand.Reader, big.NewInt(10))
		if err != nil {
			// crypto/rand 失败属系统级异常,上抛(调用方返 500)
			return "", fmt.Errorf("generate subject_no: crypto/rand failed: %w", err)
		}
		buf[i] = digits[n.Int64()]
	}
	return "HS-" + string(buf), nil
}
