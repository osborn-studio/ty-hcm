// 人事导出限流只使用私有材料根下的独立时间戳文件。
package perstore

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperbatch"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/roles"
)

// exportQuotaPrefix 固定隔离限流文件与正式业务材料。
const exportQuotaPrefix = "per-export-quota-"

// exportQuotaMaximum 单份文件最多保留六十个近期时刻。
const exportQuotaMaximum = 60

// exportQuotaBytes 限制损坏文件读取，正常时间戳数组远低于此值。
const exportQuotaBytes = 4096

// exportQuota 一次限流核验所需的完整参数。
type exportQuota struct {
	key    string        // 企业、自然人和账套的不可逆稳定摘要
	now    time.Time     // 企业排他锁内读取的数据库时刻
	window time.Duration // 滚动窗口长度
	limit  int           // 窗口内允许的最大次数
}

// ReserveExport 登记一次导出预览；正等待时长表示额度已经用尽。
func ReserveExport(key string, now time.Time, window time.Duration, limit int) (wait time.Duration, err error) {
	q := exportQuota{key: key, now: now, window: window, limit: limit}
	if err = validExportQuota(q); err != nil {
		return 0, err
	}
	root, err := materialRoot()
	if err != nil {
		return 0, err
	}
	// 根目录关闭失败也必须拒绝，不能默许未知存储状态。
	defer func() { err = errors.Join(err, root.Close()) }()
	return reserveExport(root, q)
}

// validExportQuota 校验摘要形式、窗口和次数，避免形成不受控文件名。
func validExportQuota(q exportQuota) error {
	decoded, err := hex.DecodeString(q.key)
	if err != nil || len(decoded) != 32 || q.now.IsZero() || q.window <= 0 || q.limit < 1 || q.limit > exportQuotaMaximum {
		return errors.New("人事导出限流参数无效")
	}
	return nil
}

// reserveExport 在企业排他锁内读取、裁剪并登记当前数据库时刻。
func reserveExport(root *os.Root, q exportQuota) (time.Duration, error) {
	marks, err := readExportQuota(root, q.key)
	if err != nil {
		return 0, err
	}
	marks, err = activeExportMarks(marks, q.now, q.window)
	if err != nil {
		return 0, err
	}
	// 满额时不写文件，以窗口内最早时刻计算正等待时长。
	if len(marks) >= q.limit {
		return marks[0].Add(q.window).Sub(q.now), nil
	}
	return 0, writeExportQuota(root, q.key, append(marks, q.now))
}

// readExportQuota 缺失的单个限流文件视为首次使用，其他读取失败均拒绝。
func readExportQuota(root *os.Root, key string) ([]time.Time, error) {
	f, err := root.Open(exportQuotaPrefix + key)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	marks, readErr := decodeExportQuota(f)
	return marks, errors.Join(readErr, f.Close())
}

// decodeExportQuota 只接受有限长度且至多六十项的时间戳数组。
func decodeExportQuota(r io.Reader) ([]time.Time, error) {
	raw, err := io.ReadAll(io.LimitReader(r, exportQuotaBytes+1))
	if err != nil || len(raw) > exportQuotaBytes {
		return nil, errors.New("人事导出限流文件读取失败")
	}
	var stamps []int64
	if json.Unmarshal(raw, &stamps) != nil || stamps == nil || len(stamps) > exportQuotaMaximum {
		return nil, errors.New("人事导出限流文件损坏")
	}
	return exportMarkTimes(stamps)
}

// exportMarkTimes 转换纳秒时间戳并拒绝无法属于有效窗口的非正值。
func exportMarkTimes(stamps []int64) ([]time.Time, error) {
	marks := make([]time.Time, len(stamps))
	for i, stamp := range stamps {
		if stamp <= 0 {
			return nil, errors.New("人事导出限流时刻无效")
		}
		marks[i] = time.Unix(0, stamp).UTC()
	}
	return marks, nil
}

// activeExportMarks 剔除窗口边界外的时刻，并按最早重试时刻排序。
func activeExportMarks(marks []time.Time, now time.Time, window time.Duration) ([]time.Time, error) {
	active := make([]time.Time, 0, len(marks))
	for _, mark := range marks {
		if mark.After(now) {
			return nil, errors.New("人事导出限流时刻晚于数据库时钟")
		}
		if mark.After(now.Add(-window)) {
			active = append(active, mark)
		}
	}
	sort.Slice(active, func(i, j int) bool { return active[i].Before(active[j]) })
	return active, nil
}

// writeExportQuota 先把正文完整写入同目录随机临时文件，再原子替换正式文件，失败时清理。
func writeExportQuota(root *os.Root, key string, marks []time.Time) (err error) {
	raw, err := json.Marshal(exportMarkStamps(marks))
	if err != nil {
		return err
	}
	// 临时文件独占创建后，正文未完整落盘或替换失败都删除本次临时文件。
	temp, err := stageExportQuota(root, raw)
	if err != nil {
		return err
	}
	// 同目录重命名原子替换正式文件；跨进程和重启后仍以该文件为准。
	if err = root.Rename(temp, exportQuotaPrefix+key); err != nil {
		return errors.Join(err, root.Remove(temp))
	}
	return nil
}

// exportMarkStamps 文件正文只保留时刻，不保存人员、会话或查询内容。
func exportMarkStamps(marks []time.Time) []int64 {
	stamps := make([]int64, len(marks))
	for i, mark := range marks {
		stamps[i] = mark.UnixNano()
	}
	return stamps
}

// stageExportQuota 按零六零权限独占创建随机命名的同目录临时文件，写入、同步并关闭后给出相对根的文件名；失败时删除。
func stageExportQuota(root *os.Root, raw []byte) (temp string, err error) {
	// 临时文件名只含固定前缀和随机串，不来自稳定键，也不复用任何已有文件。
	temp = exportQuotaPrefix + "tmp-" + rand.Text()
	f, err := root.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", err
	}
	// 独占创建成功后，未完整落盘的临时文件一律删除。
	if err = flushExportQuota(f, raw); err != nil {
		return "", errors.Join(err, root.Remove(temp))
	}
	return temp, nil
}

// flushExportQuota 临时文件按零六零权限创建，写入后同步并关闭。
func flushExportQuota(f *os.File, raw []byte) error {
	_, err := f.Write(raw)
	if err == nil {
		err = f.Sync()
	}
	return errors.Join(err, f.Close())
}

// ExportQuota 使用服务端核实的自然人归属与企业锁内时刻。
type ExportQuota struct {
	Tenant int64     // 企业
	Book   int64     // 账套
	Person string    // 自然人键
	Now    time.Time // 数据库时钟
}

// valid 排除未选账或无当前主体的请求。
func (q ExportQuota) valid() bool {
	return q.Tenant > 0 && q.Book > 0 && strings.TrimSpace(q.Person) != "" && !q.Now.IsZero()
}

// File 在受理事务的企业排他锁内复核同人文件总量及同范围活动任务。
func (q ExportQuota) File(ctx context.Context, tx *ent.Tx, kind, scope string) (time.Duration, error) {
	if tx == nil || !q.valid() || kind != "EXPORT" && kind != "PAYROLL" || len(scope) != 64 {
		return 0, roles.ErrInvalid
	}
	bindings, err := tx.HcmPersonBinding.Query().Where(hcmpersonbinding.PersonKey(q.Person), hcmpersonbinding.BoundAtLTE(q.Now)).IDs(ctx)
	if err != nil {
		return 0, err
	}
	if len(bindings) == 0 {
		return 0, roles.ErrForbidden
	}
	// 已经换绑或重新登录也计入原自然人的窗口。
	all := tx.HcmPerBatch.Query().Where(hcmperbatch.TenantID(q.Tenant), hcmperbatch.BookID(q.Book))
	wait, err := q.remaining(ctx, all.Clone(), bindings)
	if err != nil || wait > 0 {
		return wait, err
	}
	return 0, checkScopeBusy(ctx, all, kind, scope)
}

// checkScopeBusy 同一账套同一范围同类重任务互斥。
func checkScopeBusy(ctx context.Context, all *ent.HcmPerBatchQuery, kind, scope string) error {
	busy, err := all.Where(hcmperbatch.Kind(kind), hcmperbatch.ScopeDigest(scope), hcmperbatch.StateIn("RECEIVED", "CHECKING", "PROCESSING")).Exist(ctx)
	if err == nil && busy {
		return roles.ErrConflict
	}
	return err
}

// remaining 只取最近十次创建时刻，第十次退出窗口时允许下一次受理。
func (q ExportQuota) remaining(ctx context.Context, batches *ent.HcmPerBatchQuery, bindings []int64) (time.Duration, error) {
	const limit = 10
	rows, err := batches.Where(hcmperbatch.BindingIDIn(bindings...), hcmperbatch.CreatedAtGT(q.Now.Add(-time.Minute))).
		Order(ent.Desc(hcmperbatch.FieldCreatedAt)).Limit(limit).Select(hcmperbatch.FieldCreatedAt).All(ctx)
	if err != nil {
		return 0, err
	}
	// 拒绝时钟回退，不按到期释放处理。
	if len(rows) > 0 && rows[0].CreatedAt.After(q.Now) {
		return 0, roles.ErrConflict
	}
	if len(rows) < limit {
		return 0, nil
	}
	return rows[limit-1].CreatedAt.Add(time.Minute).Sub(q.Now), nil
}

// Preview 在企业排他锁内共用自然人和账套额度，筛选、账号和会话变化不另起窗口。
func (q ExportQuota) Preview() (time.Duration, error) {
	if !q.valid() {
		return 0, roles.ErrInvalid
	}
	key := digest([]byte(fmt.Sprintf("per-preview/%d/%d/%s", q.Tenant, q.Book, q.Person)))
	return ReserveExport(key, q.Now, time.Minute, exportQuotaMaximum)
}
