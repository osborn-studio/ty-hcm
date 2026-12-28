// 资料仓储只把不可逆引用交给草稿和冻结快照，使用范围和密文同事务建立。
package data

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per/envelope"
	"go-wind-admin/app/admin/service/internal/roles"
)

// SecretRepo 注入同一企业的密钥簿和由上游实现的实时权限复核。
type SecretRepo struct {
	AuthorizeExport PhoneExportAuthorizer                                      // 单独的整批导出授权，不复用详情或复制资格。
	Jobs            MaterialJobs                                               // 可选的受控调度来源，未安装不得退钥或清扫临时件。
	Session         roles.Actor                                                // 真实登录人和选账，导出任务必须使用原申请人。
	Uses            UseGuard                                                   // 读、识别和复制在现有锁内核对逐份期限和混件
	DB              *ent.Client                                                // 用于建立查阅凭据的独立事务
	Keys            *SecretKeys                                                // 库外核准的用途版本
	Authorize       func(context.Context, *ent.Tx, SecretRead) (string, error) // 复核会话、绑定、对象、字段及动作，返回授权摘要
	Reviewers       NameReviewers                                              // 同名候选的核对人解析，未装即不派发。
}

// SecretUse 表示已由业务层核准的单份使用范围。
type SecretUse struct {
	Tenant     int64      // 企业
	Book       int64      // 办理账套
	Command    int64      // 写入依据
	Case       int64      // 原单，可未分配
	Person     int64      // 永久号，可未分配
	Employment int64      // 工作，可未分配
	Company    string     // 所属公司
	Subject    string     // 已核主体
	Scope      string     // 独立事项
	Due        *time.Time // 有保留截止的用途必须指定
}

// SecretWrite 敏感入参只在受控事务内短暂存在。ID 的 Plain 必须是已按种类规范化的完整号码，禁止结构化载荷。
type SecretWrite struct {
	Use   SecretUse // 核准用途
	Item  string    // 资料类别
	Kind  string    // 仅证件号需要种类
	Plain []byte    `json:"-"` // 调用者负责用完清除
}

// SecretRef 带当前行版本，仅用于本次事务。冻结快照使用 Freeze 保存不变定位。
type SecretRef struct {
	Tenant  int64  `json:"tenant,string"` // 企业
	ID      int64  `json:"id,string"`     // 密文行
	UID     string `json:"uid"`           // 不变编号
	Item    string `json:"item"`          // 资料用途
	Version int64  `json:"-"`             // 期望行版本
}

// sumText 仅对密文或有独立核对要求的文件做摘要。
func sumText(body []byte) string {
	digest := sha256.Sum256(body)
	return hex.EncodeToString(digest[:])
}

// valid 校验来源及期限，正式主体与公司必须可定位。
func (u SecretUse) valid(now time.Time) bool {
	return u.Tenant > 0 && u.Book > 0 && u.Command > 0 && u.Case >= 0 && u.Person >= 0 &&
		u.Subject != "" && u.Company != "" && u.Scope != "" && (u.Due == nil || now.Before(*u.Due))
}

// secretOrigin 批次来自锁内原上传，禁止由写入方自报。
type secretOrigin struct {
	SecretWrite        // 当前已核准的资料及用途。
	batch       *int64 // 仅限已经归批的上传。
}

// Write 仅供已验权并持有业务事务的调用方使用，失败时调用者须回滚。
func (r SecretRepo) Write(ctx context.Context, tx *ent.Tx, w SecretWrite) (SecretRef, error) {
	now := time.Now().UTC()
	// 只接受合法用途，禁止为非证件资料生成证件标记。
	if tx == nil || !w.Use.valid(now) || (w.Item == "ID") != (w.Kind != "") {
		return SecretRef{}, errSecret
	}
	if r.Keys.guardWriter(ctx, tx, w.Use.Tenant, w.Item) != nil {
		return SecretRef{}, errSecret
	}
	// 两种模板的清单共用同一登记，重放不生成第二份副本。
	src := secretOrigin{SecretWrite: w}
	if w.Item == "REPORT" {
		if prior, err := r.reportOrigin(ctx, tx, &src); err != nil || prior.ID != 0 {
			return prior, err
		}
	}
	return r.writeNew(ctx, tx, src, now)
}

// writeNew 首次登记的密文和有效期限必须一起提交。
func (r SecretRepo) writeNew(ctx context.Context, tx *ent.Tx, w secretOrigin, now time.Time) (SecretRef, error) {
	v, err := r.Keys.seal(envelope.SecretRef{Tenant: w.Use.Tenant, UID: rand.Text(), Item: w.Item}, w.Plain)
	if err != nil {
		return SecretRef{}, errSecret
	}
	row, err := r.persist(ctx, tx, w, v)
	// 清除时钟和来源必须一起登记。
	if err != nil || w.Use.retain(ctx, tx, row.ID, now) != nil {
		return SecretRef{}, errSecret
	}
	return reference(row), nil
}

// reference 禁止将载体、标记和摘要混入资料快照。
func reference(row *ent.HcmPerSecret) SecretRef {
	return SecretRef{Tenant: row.TenantID, ID: row.ID, UID: row.UID, Item: row.Item, Version: row.Version}
}

// persist 存储随机密文的摘要，禁止存低熵字段的明文摘要。
func (r SecretRepo) persist(ctx context.Context, tx *ent.Tx, w secretOrigin, v sealedValue) (*ent.HcmPerSecret, error) {
	b := tx.HcmPerSecret.Create().SetTenantID(v.ref.Tenant).SetUID(v.ref.UID).SetItem(v.ref.Item).
		SetCipher(v.body).SetDigest(sumText(v.body)).SetCommandID(w.Use.Command).SetKeyVersion(v.ref.Version).SetNillableBatchID(w.batch)
	// 只有已核实的归属才能落库。
	if w.Use.Case > 0 {
		b.SetCaseID(w.Use.Case)
	}
	if w.Use.Person > 0 {
		b.SetPersonID(w.Use.Person)
	}
	// 匹配键独立，清除不要求重建标记。
	if w.Item == "ID" {
		marker, err := r.Keys.DocumentMarker(w.Kind, w.Plain)
		if err != nil {
			return nil, errSecret
		}
		b.SetMarker(marker)
	}
	return b.Save(ctx)
}

// retain 授予单独的使用期限，其他工作的副本不因此获得权限。
func (u SecretUse) retain(ctx context.Context, tx *ent.Tx, id int64, now time.Time) error {
	b := tx.HcmPerRetention.Create().SetTenantID(u.Tenant).SetSecretID(id).SetBookID(u.Book).
		SetScopeKey(u.Scope).SetFromAt(now).SetNillableDueAt(u.Due).SetState("OPEN").
		SetSubjectKey(u.Subject).SetCompanyKey(u.Company)
	// 非原单来源不伪造单号。
	if u.Case > 0 {
		b.SetCaseID(u.Case)
	}
	// 工作备注与任职共用既有用途归属，供同一计期实现复核。
	if u.Employment > 0 {
		b.SetEmploymentID(u.Employment)
	}
	return b.Exec(ctx)
}
