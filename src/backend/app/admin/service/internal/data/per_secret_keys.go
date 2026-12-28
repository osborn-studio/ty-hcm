// 企业资料的密钥登记簿只使用第八卡已核验的密封工具，不提供直接解密接口。
package data

import (
	"errors"
	"regexp"
	"sync"
	"unicode/utf8"

	"go-wind-admin/app/admin/service/internal/per/envelope"
)

// SecretKey 由库外受控设施连同独立登记的校验值提供。
type SecretKey struct {
	Item string                // 固定资料用途
	Keys envelope.EnvelopeKeys `json:"-"` // 含企业和密封版本
}

// SecretKeys 按企业装载，最高已核版本新写，其余仅供回读。
type SecretKeys struct {
	retirement sync.Mutex                              // 同一密钥簿串行核对和卸载，防止重复请求库外设施
	mu         sync.RWMutex                            // 退役与验读互斥
	tenant     int64                                   // 唯一所属企业
	versions   map[string]map[int32]*envelope.Envelope // 用途内各可读版本
	active     map[string]int32                        // 各用途写入版本
}

// sealedValue 不向接口、快照和日志暴露内容。
type sealedValue struct {
	ref  envelope.SecretRef // 认证上下文
	body []byte             // 含随机数与认证标签
}

// errSecret 是不能返回资料时的统一安全错误。
var errSecret = errors.New("资料核验未通过，拒绝使用")

// itemCode 限制可登记的业务用途和证件种类。
var itemCode = regexp.MustCompile("^[A-Z][A-Z0-9_]{0,23}$")

// NewSecretKeys 只接受同企业同匹配键的独立登记。调用方持有输入，使用完必须 clear(rows)。
func NewSecretKeys(rows []SecretKey) (*SecretKeys, error) {
	// 未提供外部登记时关闭读写。
	if len(rows) == 0 {
		return nil, errSecret
	}
	first := rows[0].Keys
	k := &SecretKeys{tenant: first.Tenant, versions: make(map[string]map[int32]*envelope.Envelope), active: make(map[string]int32)}
	seen := make(map[[32]byte]bool)
	defer clear(seen)
	// 每个用途、版本分别核对，任一错误都不返回残缺登记簿。
	for _, r := range rows {
		v := r.Keys
		if v.Tenant != first.Tenant || v.MatchCheck != first.MatchCheck || seen[v.SealKey] || !k.register(r) {
			return nil, errSecret
		}
		seen[v.SealKey] = true
	}
	return k, nil
}

// register 复用原密钥检查和标准密封方式，禁止重定义旧版。
func (k *SecretKeys) register(r SecretKey) bool {
	v, err := envelope.NewEnvelope(r.Keys)
	// 版本号必须唯一，禁止用途不明。
	if err != nil || !itemCode.MatchString(r.Item) || k.versions[r.Item][v.Version()] != nil {
		return false
	}
	// 各用途的可读版本和写入版本独立维护。
	if k.versions[r.Item] == nil {
		k.versions[r.Item] = make(map[int32]*envelope.Envelope)
	}
	k.versions[r.Item][v.Version()] = v
	k.active[r.Item] = max(k.active[r.Item], v.Version())
	return true
}

// seal 忽略调用者提供的旧密钥版本，始终使用已核新版本。
func (k *SecretKeys) seal(ref envelope.SecretRef, plain []byte) (sealedValue, error) {
	// 未加载配置不得退回明文。
	if k == nil {
		return sealedValue{}, errSecret
	}
	k.mu.RLock()
	defer k.mu.RUnlock()
	ref.Version = k.active[ref.Item]
	body, err := k.versions[ref.Item][ref.Version].Seal(ref, plain)
	// 对外屏蔽内部失败原因。
	if err != nil {
		return sealedValue{}, errSecret
	}
	return sealedValue{ref: ref, body: body}, nil
}

// open 只在受控仓储内按认证上下文精确取版，不逐个尝试。
func (k *SecretKeys) open(v sealedValue) ([]byte, error) {
	// 空配置拒读，版本不匹配由原工具拒绝。
	if k == nil {
		return nil, errSecret
	}
	k.mu.RLock()
	defer k.mu.RUnlock()
	return k.versions[v.ref.Item][v.ref.Version].Open(v.ref, v.body)
}

// OpeningRef 只在企业内按用途比较等值，不向调用方暴露原文或密钥。
func (k *SecretKeys) OpeningRef(item string, plain []byte) (string, error) {
	if k == nil || !itemCode.MatchString(item) || len(plain) == 0 || !utf8.Valid(plain) {
		return "", errSecret
	}
	k.mu.RLock()
	defer k.mu.RUnlock()
	return k.versions["ID"][k.active["ID"]].OpeningRef(item, plain)
}

// DocumentMarker 按证件种类和已规范化的完整号码分域，禁止用尾号代替。
func (k *SecretKeys) DocumentMarker(kind string, number []byte) (string, error) {
	// 本层不猜测各证件的规范化方法。
	if k == nil || !itemCode.MatchString(kind) || len(number) == 0 || !utf8.Valid(number) || utf8.RuneCount(number) > 64 {
		return "", errSecret
	}
	k.mu.RLock()
	defer k.mu.RUnlock()
	// 长度前缀避免不同种类和号码拼接歧义。
	data := append(append([]byte{byte(len(kind))}, kind...), number...)
	defer clear(data)
	return k.versions["ID"][k.active["ID"]].Marker(data)
}

// EntryIntent 仅允许已选企业的受控用途生成本人命令摘要。
func (k *SecretKeys) EntryIntent(tenant int64, raw []byte) (string, error) {
	if k == nil || k.tenant != tenant {
		return "", errSecret
	}
	k.mu.RLock()
	defer k.mu.RUnlock()
	return envelope.EntryIntentDigest(k.versions["REASON"][k.active["REASON"]], raw)
}
