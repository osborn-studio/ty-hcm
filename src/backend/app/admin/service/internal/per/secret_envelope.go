// 业务和旧值转换共用同一套密封定义，隔离迁移与业务权限层的依赖。
package per

import "go-wind-admin/app/admin/service/internal/per/envelope"

// EnvelopeKeys 是库外按用途分离的密钥材料。
type EnvelopeKeys = envelope.EnvelopeKeys

// SecretRef 是加密后不能改动的企业和业务定位。
type SecretRef = envelope.SecretRef

// Envelope 通过构造入口校验后才能使用。
type Envelope = envelope.Envelope

// NewEnvelope 核实独立留存的密钥校验值。
func NewEnvelope(k EnvelopeKeys) (*Envelope, error) { return envelope.NewEnvelope(k) }
