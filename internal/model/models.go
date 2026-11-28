package model

import "time"

type User struct {
	ID           int64      `json:"id"`
	Username     string     `json:"username"`
	DisplayName  string     `json:"display_name"`
	Email        string     `json:"email"`
	PasswordHash string     `json:"-"`
	Role         string     `json:"role"`
	Enabled      bool       `json:"enabled"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
	DeletedAt    *time.Time `json:"-"`

	// 会话吊销基线：晚于该时间签发的 JWT 才有效；NULL 表示从未吊销
	SessionRevokedAt *time.Time `json:"-"`

	// 双因子认证（TOTP）
	TOTPSecret        string   `json:"-"` // 明文列（历史数据）；新数据存 TOTPSecretEnc
	TOTPSecretEnc     string   `json:"-"` // AES-256-GCM 密文 base64（与渠道配置加密同源）；空表示尚未加密升级
	TOTPEnabled       bool     `json:"totp_enabled"`
	TOTPLastCounter   uint64   `json:"-"` // 最近成功验证的时间步计数器（防重放）
	TOTPRecoveryCodes []string `json:"-"`
	TOTPRecoveryJSON  string   `json:"-"`
}

type Channel struct {
	ID         int64             `json:"id"`
	UserID     int64             `json:"user_id"`
	Type       string            `json:"type"`
	Name       string            `json:"name"`
	Category   string            `json:"category"`
	Config     map[string]string `json:"config"`
	ConfigJSON string            `json:"-"`
	Enabled    bool              `json:"enabled"`
	CreatedAt  time.Time         `json:"created_at"`
	UpdatedAt  time.Time         `json:"updated_at"`
	DeletedAt  *time.Time        `json:"-"`
}

type TemplateVar struct {
	Name        string `json:"name"`
	Type        string `json:"type"`
	Description string `json:"description"`
	Default     string `json:"default"`
}

type Template struct {
	ID            int64         `json:"id"`
	UserID        int64         `json:"user_id"`
	Name          string        `json:"name"`
	Category      string        `json:"category"`
	Enabled       bool          `json:"enabled"`
	Subject       string        `json:"subject"`
	ContentMD     string        `json:"content_md"`
	Variables     []TemplateVar `json:"variables"`
	VariablesJSON string        `json:"-"`
	CreatedAt     time.Time     `json:"created_at"`
	UpdatedAt     time.Time     `json:"updated_at"`
	DeletedAt     *time.Time    `json:"-"`
}

type Task struct {
	ID               int64             `json:"id"`
	UserID           int64             `json:"user_id"`
	Name             string            `json:"name"`
	ChannelID        int64             `json:"channel_id"`
	ChannelIDs       []int64           `json:"channel_ids,omitempty"`
	ChannelIDsJSON   string            `json:"-"`
	Category         string            `json:"category"`
	TemplateID       int64             `json:"template_id"`
	TriggerType      string            `json:"trigger_type"`
	Receivers        []string          `json:"receivers"`
	ReceiversJSON    string            `json:"-"`
	CronExpr         string            `json:"cron_expr"`
	APIKey           string            `json:"api_key,omitempty"`
	HMACSecret       string            `json:"hmac_secret,omitempty"`
	RequireSignature bool              `json:"require_signature"`
	AllowedIPs       []string          `json:"allowed_ips,omitempty"`
	AllowedIPsJSON   string            `json:"-"`
	Variables        map[string]string `json:"variables,omitempty"`
	VariablesJSON    string            `json:"-"`
	LockedBy         string            `json:"-"`
	LockedAt         *time.Time        `json:"-"`
	Enabled          bool              `json:"enabled"`
	LastRunAt        *time.Time        `json:"last_run_at"`
	NextRunAt        *time.Time        `json:"next_run_at"`
	CreatedAt        time.Time         `json:"created_at"`
	UpdatedAt        time.Time         `json:"updated_at"`
	DeletedAt        *time.Time        `json:"-"`
}

type TaskLog struct {
	ID          int64     `json:"id"`
	TaskID      int64     `json:"task_id"`
	ChannelID   int64     `json:"channel_id"`
	Category    string    `json:"category"` // 任务的当前分类（读取时 JOIN tasks 得到，不落库）
	Subject     string    `json:"subject"`
	Content     string    `json:"content"`
	Status      string    `json:"status"`
	Request     string    `json:"request"`
	Response    string    `json:"response"`
	ErrorMsg    string    `json:"error_msg"`
	RetryCount  int       `json:"retry_count"`
	TriggerType string    `json:"trigger_type"`
	TriggerBy   string    `json:"trigger_by"`
	TriggerIP   string    `json:"trigger_ip"`
	SentAt      time.Time `json:"sent_at"`
}

type SendJob struct {
	ID          int64      `json:"id"`
	TaskID      int64      `json:"task_id"`
	LogID       int64      `json:"-"`
	TriggerType string     `json:"-"`
	TriggerBy   string     `json:"-"`
	TriggerIP   string     `json:"-"`
	VarsJSON    string     `json:"-"`
	Status      string     `json:"status"`
	ClaimedBy   string     `json:"-"`
	ClaimedAt   *time.Time `json:"-"`
	Attempts    int        `json:"attempts"`
	NextRetryAt *time.Time `json:"-"`
	LastError   string     `json:"-"`
	// DoneTargets 已成功发送的目标（"c:<channel_id>" / "e:<channel_id>:<addr>"），
	// 队列重试时跳过这些目标，只重发失败的渠道/接收人。
	DoneTargets string     `json:"-"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
	SentAt      *time.Time `json:"-"`
	DedupeKey   string     `json:"-"`
}

// Category 共享分类：渠道、模板、任务统一引用的分类池。
type Category struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
}
