// PostgreSQL 17 下两份独立模式首次与重复安装实测一致的目录摘要。
package migrations

// per0010TrustedFingerprint 仅对应冻结的 0010，后续扩展阶段另行核准。
const per0010TrustedFingerprint = "cb40405762467b69a5dc6074640c679afc1da1170569bf20ac50047f243cdcb9"

// per0004TrustedFingerprint 对应同一迁移版本的兼容扩展，未启用后续业务约束。
const per0004TrustedFingerprint = "02edb9c1bf71c5c2be8054f69975d10e5854dd498169ce3bd8430d75d1924a46"

// per0005TrustedFingerprint 资料兼容表在两模式重装和历史升级后同构。
const per0005TrustedFingerprint = "acb8726276aa204876e9e7d218228fcf4f098adb5f02315f4683b5085226d17c"

// per0006TrustedFingerprint 期间扩展保留三列席位键，空库和升级重装同构。
const per0006TrustedFingerprint = "716e62418b9f740226b3711ef3f58afb09e9fb12bf1463c448e8a2f366f4c2fd"

// per0007TrustedFingerprint 报到交接扩展的新装、重复安装和旧版升级应同构。
const per0007TrustedFingerprint = "d78e7db62276838e20ae4caace70cc8086ac3ee9eeb23c24e184021fb52405ba"

// per0011TrustedFingerprint 保留第一批 948ec78 的保护目录，作为受控增量起点。
const per0011TrustedFingerprint = "2fffed19f5c2e677b992f912b0dd2adbcf30d1f9bd6eaead71c5268d2e48fd17"

// per0011IncrementFingerprint 同次登记查版索引和编号改挂保护，席位排他定义不变。
const per0011IncrementFingerprint = "d8e4fb6263f0899989108a4ca7f302d1120fc7c9db11b8e5e1f06ca5f84432a2"

// perSeatReleaseFingerprint 保留整片释放增量，允许该版本的保护库继续升级。
const perSeatReleaseFingerprint = "3f32ca4fc5015caeb8f91b17d6cc10264ce10ad557573c4bb1077ff09471900c"

// perRelationFingerprint 两套独立安装核验，含整片释放及新用工关系轴。
const perRelationFingerprint = "897ad320d60e31895bffb0d6d70cfe4d3e84ae51198b5a9eaabfbeac6a43d94a"

// perPaidMonthFingerprint 关系轴之后核对原月单发、日覆盖证明和补差交接。
const perPaidMonthFingerprint = "80ff989ec34b749176fc5591a49f14f1d75dec72310e550f4883778b63dab137"

// perMultiOriginFingerprint 月单发之后同一工作多原单重切及关联事实清单核验。
const perMultiOriginFingerprint = "ff70e4f8c2d373da64e8e2e3f05af3d155631174ae78c0852e57542448d62260"

// perCardOwnerFingerprint 多原单保护之后只允许核准合并事务引用原主正在使用的那一版卡。
const perCardOwnerFingerprint = "f50346919accb98a753c382afa3c0a4f256c8ad7a14fbf0387d7093148c35dee"

// perRelationReturnFingerprint 整卡保护之后允许已批准的追溯劳务整段退占。
const perRelationReturnFingerprint = "c8147c97189b5b14ff50093ee30c0715f140a7d920cb040a015f52ac8439a013"

// perAgentTokenFingerprint 整段退占之后只增加个人令牌表，原有的表、约束和函数都不变。
const perAgentTokenFingerprint = "47f17c984e3d7842be9accded054d88d68f2a7b0448ee71099ece68df2b14588"

// PERGuardFingerprint 返回签发保护阶段许可的登记目标，独立于任何待检数据库。
func PERGuardFingerprint() string {
	return perAgentTokenFingerprint
}
