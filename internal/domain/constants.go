package domain

// 具名常量只固化权威正文可证的值；未冻结候选一律用「未配置」哨兵，不设线上默认。

// 清单 Body 按解析前实际 UTF-8 字节计上限，含边界；方案 §5.2 已确认取舍。
const ManifestBodyLimitBytes = 65_536

// 原 Idempotency-Key 的 ASCII 长度范围。
const (
	IdempotencyKeyMinBytes = 16
	IdempotencyKeyMaxBytes = 128
)

// 摘要统一 sha256: 加 64 位小写十六进制，故完整长度为 71 字符。
const (
	DigestPrefix     = "sha256:"
	DigestHexLength  = 64
	DigestTotalChars = 71
)

// 清单 slot 从 1 连续升序且同一 slot 唯一。
const ManifestFirstSlot = 1

// 14 项正式目录与 3 个默认关闭私有候选；A14 属任务中心，不计入本服务。
const (
	CatalogOperationCount = 14
	CandidateRouteCount   = 3
)

// 列表分页默认值与上限（成果 API 分册／A0 台账可证）。
const (
	ListLimitDefault = 50
	ListLimitMaximum = 100
)

// 唯一票据动作；票据 URL 不是可单独转让的凭据。
const (
	TicketActionRead     = "READ"
	TicketActionDownload = "DOWNLOAD"
)

// 三条状态轴，各自独立演化，不合并成单一枚举。
const (
	SubmissionReserved         = "RESERVED"
	SubmissionReceiving        = "RECEIVING"
	SubmissionVerifying        = "VERIFYING"
	SubmissionCommitted        = "COMMITTED"
	SubmissionQuarantined      = "QUARANTINED"
	SubmissionRecoveryRequired = "RECOVERY_REQUIRED"

	PartPending  = "PENDING"
	PartIntent   = "INTENT"
	PartVerified = "VERIFIED"
	PartUnknown  = "UNKNOWN"

	OperationAccepted         = "ACCEPTED"
	OperationVerifying        = "VERIFYING"
	OperationSucceeded        = "SUCCEEDED"
	OperationFailed           = "FAILED"
	OperationRecoveryRequired = "RECOVERY_REQUIRED"
)

// 两分支存储类型（评审稿 ck_upload_part_storage_kind 可证）。
const (
	StorageKindInline = "INLINE"
	StorageKindObject = "OBJECT"
)

// 未冻结哨兵：票据时效、流中复查预算、防重期、容量阈值与出站超时。
// 0 表示「未配置」，对应失败关闭或仅隔离候选配置，禁止解释为不限量或线上默认。
const (
	TicketTTLUnset            = 0
	StreamRecheckBudgetUnset  = 0
	IdempotencyRetentionUnset = 0
	LargeObjectThresholdUnset = 0
	OutboundTimeoutUnset      = 0
)
