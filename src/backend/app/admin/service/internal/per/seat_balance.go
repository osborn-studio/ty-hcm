// 日余额复用送审的有效期、单位上限和重复占用判断。
package per

// SeatBalance 仅展示单日总数，不携带占用主体。
type SeatBalance struct {
	Limit int32 // 核准总数
	Used  int32 // 已实占
	Held  int32 // 审批中
	Free  int32 // 可用
}

// Balance 限定单个业务日，预占是全部有效占用的子集。
func (q SeatNeed) Balance(limits []SeatLimit, rows, held []SeatPart) (SeatBalance, error) {
	w, err := q.window(limits, rows)
	// 已核准零额度的岗位仍可向页面展示。
	if err == ErrZeroCapacity {
		return SeatBalance{}, nil
	}
	if err != nil {
		return SeatBalance{}, err
	}
	// 窗口已排除同一单位重复占用。
	busy := int32(len(w.busy))
	v := SeatBalance{Limit: w.limit, Free: w.limit - busy, Used: busy}
	for _, p := range held {
		if p.Quota == q.Quota && intersectsWindow(p.Period, q.Period) {
			v.Held++
			v.Used--
		}
	}
	return v, nil
}
