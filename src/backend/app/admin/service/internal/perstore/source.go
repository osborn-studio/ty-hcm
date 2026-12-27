// Package perstore 以企业受控规则和原始来源为依据核对人员身份。
package perstore

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"time"

	// 共用平台的事务和身份模型。
	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
)

// Lookup 由已获权的会话与核准行引用组成，不含客户端人员资料。
type Lookup struct {
	Trace   string    // 仅待核回查提供，初次预览留空
	Tenant  int64     // 企业
	Book    int64     // 账套
	Day     time.Time // 账套自然日，按 UTC 零时表示
	Store   string    // 实际获权门店键
	Key     string    // 原始行标识
	Version int64     // 指定的核准版本
}

// approval 来源仅由批准记录定位，禁止从请求接收路径。
type approval struct {
	Tracking   string `json:"tracking"`   // 独立随机的待核跟踪号
	Owner      string `json:"owner"`      // 核准责任人
	Book       string `json:"bookId"`     // 办理范围
	Store      string `json:"store"`      // 核准门店
	Company    string `json:"company"`    // 工号域
	Domain     string `json:"domain"`     // 外部系统域
	FileDigest string `json:"fileDigest"` // 核准原始字节
	Match      string `json:"matchRule"`  // 查重规则
	Number     string `json:"numberRule"` // 编号规则
}

// matching 限定证件核验域和已认可的外部来源。
type matching struct {
	Domain       string `json:"domain"`       // 来源系统
	Company      string `json:"company"`      // 适用公司
	VerifiedType string `json:"verifiedType"` // 证件核验域
}

// sourceSnapshot 只在一次事务中使用。
type sourceSnapshot struct {
	Lookup          // 身份及行引用
	scope  approval // 核准范围
	row    evidence // 已验证证据
	proof  string   // 来源核准依据
}

// PolicyForUse 兼容旧流程仅限切换前的原始五列更新保护。缺失、停用和切换后的目录均不放行旧版新采用。
func PolicyForUse() predicate.HcmPerPolicy {
	return p.Or(p.State("CONFIRMED"), p.And(p.State("LEGACY"), func(s *sql.Selector) {
		s.Where(sql.ExprP(`EXISTS (SELECT FROM pg_trigger WHERE tgrelid='hcm_per_policy'::regclass
 AND tgname='tr_per_policy_version' AND tgenabled='O' AND tgtype=19 AND cardinality(tgattr)=5)
 AND NOT EXISTS (SELECT FROM pg_trigger WHERE tgrelid='hcm_per_policy'::regclass AND tgname='tr_per_policy_continuity')`))
	}))
}

// policy 不带原签认引用的采用只能使用当前业务准许的版本。
func (q Lookup) policy(ctx context.Context, db *ent.Client, kind, key string) (*ent.HcmPerPolicy, error) {
	return q.approvedPolicy(ctx, db, policyScope{q.Tenant, kind, key}, PolicyForUse())
}

// approvedPolicy 回查原件的调用方另须核对冻结签名或原号和版号。
func (q Lookup) approvedPolicy(ctx context.Context, db *ent.Client, k policyScope, states predicate.HcmPerPolicy) (*ent.HcmPerPolicy, error) {
	row, err := db.HcmPerPolicy.Query().Where(p.TenantID(q.Tenant), p.Kind(k.kind), p.PolicyKey(k.key), states,
		p.ValidFromLTE(q.Day), p.Or(p.ValidUntilIsNil(), p.ValidUntilGT(q.Day))).ForShare().Only(ctx)
	// 来源不存在与底层存储故障分别处理。
	if ent.IsNotFound(err) {
		return nil, roles.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	// JSONB 会调整键序和空白，摘要按统一规范化字节核对。
	body, err := normalizedSpec(row.Spec)
	if err != nil || digest(body) != row.Digest || row.ApprovalRef == "" {
		return nil, roles.ErrConflict
	}
	return row, nil
}

// digest 受控文件检查原始字节，规则使用规范化对象。
func digest(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

// loadSource 先验证企业、版本、责任人与范围，后读取已核准证据。
func (q Lookup) loadSource(ctx context.Context, db *ent.Client) (sourceSnapshot, error) {
	s := sourceSnapshot{Lookup: q}
	row, err := q.policy(ctx, db, "APPROVAL", q.Key)
	if err != nil {
		return s, err
	}
	// 请求只能精确引用已批准的原版本。
	if row.RevisionNo != q.Version || decode(row.Spec, &s.scope) != nil {
		return s, roles.ErrConflict
	}
	if s.scope.Book != fmt.Sprint(q.Book) || s.scope.Store != q.Store {
		return s, roles.ErrNotFound
	}
	s.proof = row.ApprovalRef
	return s.loadEvidence(ctx, db)
}

// normalizedSpec 使用排序后的对象键及原始数字文本，避免大整数被浮点化。
func normalizedSpec(data []byte) ([]byte, error) {
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	var spec map[string]any
	if err := d.Decode(&spec); err != nil {
		return nil, err
	}
	return json.Marshal(spec)
}

// decode 对平面来源逐键核对标签，拒绝大小写别名、未知字段和空值。
func decode(data []byte, v any) error {
	var fields map[string]json.RawMessage
	if !scopecatalog.ValidDocument(data) || json.Unmarshal(data, &fields) != nil {
		return roles.ErrConflict
	}
	if !approvedKeys(fields, reflect.TypeOf(v).Elem()) || len(fields) != 0 {
		return roles.ErrConflict
	}
	return json.Unmarshal(data, v)
}

// approvedKeys 只接受字段标签的实际名称，内嵌结构共享同一层白名单。
func approvedKeys(fields map[string]json.RawMessage, t reflect.Type) bool {
	for n := 0; n < t.NumField(); n++ {
		f := t.Field(n)
		if f.Anonymous && f.Type.Kind() == reflect.Struct {
			if !approvedKeys(fields, f.Type) {
				return false
			}
			continue
		}
		// 只使用标签字段名，忽略省略空值等序列化选项。
		key, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if key == "" || key == "-" {
			continue
		}
		if string(fields[key]) == "null" {
			return false
		}
		delete(fields, key)
	}
	return true
}
