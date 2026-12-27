// 政策发布和人事执行共用锁期业务码，不依赖登记类别或处理方。
package per

import "slices"

// PeriodLockCodes 返回可发布的完整词表和与冻结业务无关的已知码。
// 发布时传空，只用词表。执行及第 5 批离职、改期和取消查锁时只排除无关码，
// 以便本公司改写期间内的未知历史锁仍能阻断办理。
func PeriodLockCodes(business string) (known, unrelated []string) {
	known = []string{"PER", "ENTRY", "EXIT", "TRANSFER", "MOVE"}
	// PER 表示全部人事，只有具体且已知的冻结业务才能缩小查锁范围。
	if business == "PER" || !slices.Contains(known, business) {
		return known, nil
	}
	for _, code := range known {
		// 全部人事锁覆盖每类业务，调动还属于异动。
		if code == "PER" || code == business || code == "MOVE" && business == "TRANSFER" {
			continue
		}
		unrelated = append(unrelated, code)
	}
	return known, unrelated
}
