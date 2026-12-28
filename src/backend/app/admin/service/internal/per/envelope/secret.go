// 在受控边界核验库外密钥，按不可变身份密封资料。这里不提供业务授权。
package envelope

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"unicode/utf8"
)

// EnvelopeKeys 由库外设施供给，校验值必须独立留存。
type EnvelopeKeys struct {
	Tenant     int64    // 所属企业
	Version    int32    // 密封密钥版本
	SealKey    [32]byte // 仅用于资料加密
	MatchKey   [32]byte // 企业匹配根键，核验请求另分域派生子键
	SealCheck  [32]byte // 已登记密封校验值
	MatchCheck [32]byte // 固定匹配校验值
}

// SecretRef 标识不可移动的企业内资料。
type SecretRef struct {
	Tenant  int64  // 企业编号
	UID     string // 不变资料号
	Item    string // 用途
	Version int32  // 密钥版本
}

// Envelope 不缓存明文，调用者负责验明读取资格。
type Envelope struct {
	tenant  int64       // 已核企业
	version int32       // 已核版本
	gcm     cipher.AEAD // 自动生成随机数的标准库实现
	match   [32]byte    // 企业匹配密钥
}

// errSecret 一律不向调用方泄露错误原文或材料。
var errSecret = errors.New("资料核验失败，保持隔离")

// secretMAC 使用独立域区分核验值和匹配标记。
func secretMAC(key [32]byte, domain string, data []byte) [32]byte {
	h := hmac.New(sha256.New, key[:])
	h.Write([]byte(domain))
	h.Write(data)
	return [32]byte(h.Sum(nil))
}

// Checks 仅供受控登记和核验，切换密封版本时不改变证件匹配键。
func (k EnvelopeKeys) Checks() ([32]byte, [32]byte) {
	tenant := binary.BigEndian.AppendUint64(nil, uint64(k.Tenant))
	version := binary.BigEndian.AppendUint32(tenant, uint32(k.Version))
	return secretMAC(k.SealKey, "PER/SEAL/", version), secretMAC(k.MatchKey, "PER/MATCH/", tenant)
}

// NewEnvelope 只接受两把已登记、非空且相互独立的企业级密钥。
func NewEnvelope(k EnvelopeKeys) (*Envelope, error) {
	a, b := k.Checks()
	empty := [32]byte{}
	// 每一用途都必须有独立且匹配的库外凭据。
	if k.Tenant <= 0 || k.Tenant > 1<<32-1 || k.Version <= 0 || k.SealKey == empty || k.MatchKey == empty || k.SealKey == k.MatchKey ||
		!hmac.Equal(a[:], k.SealCheck[:]) || !hmac.Equal(b[:], k.MatchCheck[:]) {
		return nil, errSecret
	}
	block, err := aes.NewCipher(k.SealKey[:])
	if err != nil {
		return nil, errSecret
	}
	// 标准库自行生成并前置十二字节随机数。
	gcm, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, errSecret
	}
	return &Envelope{tenant: k.Tenant, version: k.Version, gcm: gcm, match: k.MatchKey}, nil
}

// context 以固定宽度数字和逐段字节长度消除拼接歧义。
func (v *Envelope) context(ref SecretRef) ([]byte, error) {
	// 空实例、跨企业或不受支持的版本均不可访问。
	if v == nil || v.gcm == nil || v.tenant != ref.Tenant || v.version != ref.Version || len(ref.Item) == 0 || len(ref.Item) > 24 ||
		len(ref.UID) == 0 || len(ref.UID) > 64 || !utf8.ValidString(ref.UID) || !utf8.ValidString(ref.Item) {
		return nil, errSecret
	}
	data := binary.BigEndian.AppendUint64([]byte("PER/DATA/"), uint64(ref.Tenant))
	data = binary.BigEndian.AppendUint32(data, uint32(ref.Version))
	data = append(append(data, byte(len(ref.UID))), ref.UID...)
	return append(append(data, byte(len(ref.Item))), ref.Item...), nil
}

// Seal 每次生成独立密文，拒绝空材料。
func (v *Envelope) Seal(ref SecretRef, plain []byte) ([]byte, error) {
	ctx, err := v.context(ref)
	// 先校验身份，再交给标准库密封。
	if err != nil || len(plain) == 0 {
		return nil, errSecret
	}
	return v.gcm.Seal(nil, nil, plain, ctx), nil
}

// Open 认证完全通过才返回原文。
func (v *Envelope) Open(ref SecretRef, data []byte) ([]byte, error) {
	ctx, err := v.context(ref)
	if err != nil {
		return nil, errSecret
	}
	plain, err := v.gcm.Open(nil, nil, data, ctx)
	// 任何失败都只返回固定错误。
	if err != nil || len(plain) == 0 {
		return nil, errSecret
	}
	return plain, nil
}

// Marker 只接受受控入口已规范化的证件号码，域与加密版本无关。
func (v *Envelope) Marker(number []byte) (string, error) {
	// 不为缺失证件制造相同标记。
	if v == nil || v.gcm == nil || len(number) == 0 {
		return "", errSecret
	}
	scope := binary.BigEndian.AppendUint64(nil, uint64(v.tenant))
	mac := secretMAC(v.match, "PER/IDENTITY/", append(scope, number...))
	return hex.EncodeToString(mac[:]), nil
}

// OpeningRef 按用途为企业内等值核对派生带密钥引用，不还原原文。
func (v *Envelope) OpeningRef(item string, plain []byte) (string, error) {
	if v == nil || v.gcm == nil || item == "" || len(item) > 24 || len(plain) == 0 {
		return "", errSecret
	}
	// 企业、用途和原文逐段有界，避免拼接歧义。
	scope := binary.BigEndian.AppendUint64(nil, uint64(v.tenant))
	scope = append(scope, byte(len(item)))
	scope = append(scope, item...)
	scope = append(scope, plain...)
	mac := secretMAC(v.match, "PER/OPENING/", scope)
	return hex.EncodeToString(mac[:]), nil
}

// PhotoReviewDigest 在企业内为核验请求单独派生匹配子键，密封换版不改变重试结果。
func PhotoReviewDigest(v *Envelope, request []byte) (string, error) {
	if v == nil || v.gcm == nil || len(request) == 0 {
		return "", errSecret
	}
	// 复用受控摘要，与证件查重和密钥校验值分别隔离。
	tenant := binary.BigEndian.AppendUint64(nil, uint64(v.tenant))
	key := secretMAC(v.match, "PER/PHOTO_REVIEW/KEY/", tenant)
	defer clear(key[:])
	mac := secretMAC(key, "PER/PHOTO_REVIEW/V2/", request)
	return hex.EncodeToString(mac[:]), nil
}

// Version 返回经库外凭据核准的当前写入密钥版本。
func (v *Envelope) Version() int32 {
	if v == nil {
		return 0
	}
	return v.version
}

// EntryIntentDigest 使用独立用途的企业匹配键，受理摘要不受密封换版影响。
func EntryIntentDigest(v *Envelope, request []byte) (string, error) {
	if v == nil || v.gcm == nil || len(request) == 0 {
		return "", errSecret
	}
	tenant := binary.BigEndian.AppendUint64(nil, uint64(v.tenant))
	key := secretMAC(v.match, "PER/SELF_ENTRY/KEY/", tenant)
	defer clear(key[:])
	mac := secretMAC(key, "PER/SELF_ENTRY/V1/", request)
	return hex.EncodeToString(mac[:]), nil
}
