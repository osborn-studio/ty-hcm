// 初始管理人核准本人后，允许在保留原有覆盖的前提下首次建立人员关联。
package accounts

import (
	"crypto/sha256"
	"encoding/json"
	"strconv"
	"time"

	"go-wind-admin/app/admin/service/internal/accountwrite"
	"go-wind-admin/app/admin/service/internal/adminscope"
	"go-wind-admin/app/admin/service/internal/continuity"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
)

// firstLink 预览与确认共用核验路径，不符合保留条件时继续常规清退保护。
func (x session) firstLink(p *pending, windows []continuity.Window) error {
	// 当前操作者须为正在办理的管理人，不允许换绑或附带其他授权。
	if p.Input.Action != "BIND" || p.Input.ID != x.actor.UserID || p.Member != x.actor.MembershipID ||
		p.View.Assignments != 1 || p.View.Delegations != 0 || !x.activeManager(windows) {
		return nil
	}
	cat, err := scopecatalog.Load(x.actor.TenantID, x.actor.BookID)
	// 受控目录损坏时不能信任其中的部分数据。
	if err != nil {
		return ErrDirectory
	}
	// 已核准的人员键与当前账套登记的管理人必须完全相同。
	if p.Person.PersonKey == "" || cat.ManagerKey(x.actor.UserID) != p.Person.PersonKey {
		return nil
	}
	return x.keepAssignment(p, windows, cat.Version)
}

// activeManager 仅核实本人当前具备完整的账套管理权限，其他管理人的时段独立保留。
func (x session) activeManager(windows []continuity.Window) bool {
	key := strconv.FormatInt(x.actor.BookID, 10)
	// 时间线以核验时刻为起点，尚未生效的管理权不能用于本人关联。
	for _, w := range windows {
		if w.Scope == key && w.TenantID == x.actor.TenantID && w.UserID == x.actor.UserID && w.Start.Equal(x.snapshot.Now) {
			return true
		}
	}
	return false
}

// keepAssignment 锁定原分配，预览和审计只统计实际终止的分配数。
func (x session) keepAssignment(p *pending, windows []continuity.Window, version string) error {
	original, err := accountwrite.InitialAdmin(x.ctx, x.tx, p.writeInput(x.snapshot), x.actor.BookID)
	// 证据不足时不设置保留标志，数据库故障直接阻断。
	if err != nil || original == (accountwrite.FirstLink{}) {
		return err
	}
	p.Admin, p.ManagerVersion = original, version
	p.View.Assignments, p.View.PreservesAdmin = 0, true
	p.Coverage, err = x.windowDigest(windows)
	return err
}

// windowDigest 只统一当前覆盖随核验时间移动的起点，所有固定起止时刻都须保持不变。
func (x session) windowDigest(windows []continuity.Window) ([sha256.Size]byte, error) {
	// 时间线按账套、起点和账号稳定排序，仅操作本次核验独占的结果。
	for i := range windows {
		if windows[i].Start.Equal(x.snapshot.Now) {
			windows[i].Start = time.Time{}
		}
	}
	// 只在票据内保留摘要，避免缓存整家企业的人员时段。
	raw, err := json.Marshal(windows)
	return sha256.Sum256(raw), err
}

// checkPreserved 以同一核验时刻比较全部已排序的管理时段，遗漏或扩大都必须回滚。
func (x session) checkPreserved(p pending) error {
	// 普通变更在写前已按移除后的时段核验。
	if !p.View.PreservesAdmin {
		return nil
	}
	after, err := adminscope.Timeline(x.ctx, x.tx.Client(), x.actor.TenantID, x.snapshot.Now)
	// 写后任何读取故障均不得提交。
	if err != nil {
		return err
	}
	digest, err := x.windowDigest(after)
	// 不允许保留条件改变后仍然提交。
	if err != nil {
		return err
	}
	if digest != p.Coverage {
		return ErrLastAdmin
	}
	return nil
}
