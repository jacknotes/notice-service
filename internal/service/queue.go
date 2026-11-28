package service

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"notice-service/internal/model"
	"notice-service/internal/repository"
	"notice-service/internal/scheduler"
)

var errTaskDisabled = errors.New("任务已禁用")

// Trigger 描述一次发送的触发来源（写入发送日志：谁触发 / 从哪个 IP / 触发方式）。
// Attempt 为本次尝试的序号（0=首次，1=第一次重试，…），由队列从 send_jobs.attempts 传入，
// 写入日志 retry_count，反映该发送实际重试了几次。
type Trigger struct {
	// Type 触发方式：cron（定时）/ webhook（API）/ manual（立即发送）/ retry（日志重试）。
	Type string
	// By 触发人用户名（webhook 统一记 "webhook"，cron 统一记 "scheduler"）。
	By string
	// IP 触发来源 IP（cron 无来源为空）。
	IP string
	// Attempt 本次尝试序号（0=首次尝试，无重试）。
	Attempt int
}

// QueueConfig 发送队列的运行时参数（来自 config 或测试直接构造）。
type QueueConfig struct {
	Workers            int
	PollInterval       time.Duration
	MaxAttempts        int
	RetryBackoff       []time.Duration
	ClaimTTL           time.Duration
	LogRetentionDays   int
	JobRetentionDays   int
	AuditRetentionDays int
}

// QueueService 持久化发送队列：入队落库，worker 池认领并发送。
// 多副本通过 MySQL 原子条件 UPDATE 保证不重复，陈旧认领自动接管，
// 重试由 next_retry_at 调度（取代发送内部的 sleep 重试）。
type QueueService struct {
	db         *sql.DB
	jobRepo    *repository.SendJobRepo
	taskRepo   *repository.TaskRepo
	logRepo    *repository.TaskLogRepo
	auditRepo  *repository.AuditRepo
	rateLimit  *repository.RateLimitRepo
	ns         *NotificationService
	cfg        QueueConfig
	instanceID string
	stopCh     chan struct{}
	stopOnce   sync.Once
	wg         sync.WaitGroup
}

func NewQueueService(db *sql.DB, ns *NotificationService, cfg QueueConfig, instanceID string) *QueueService {
	return &QueueService{
		db:         db,
		jobRepo:    repository.NewSendJobRepo(db),
		taskRepo:   repository.NewTaskRepo(db),
		logRepo:    repository.NewTaskLogRepo(db),
		auditRepo:  repository.NewAuditRepo(db),
		rateLimit:  repository.NewRateLimitRepo(db),
		ns:         ns,
		cfg:        cfg,
		instanceID: instanceID,
	}
}

func (q *QueueService) Start() {
	q.stopCh = make(chan struct{})
	for i := 0; i < q.cfg.Workers; i++ {
		q.wg.Add(1)
		go q.workerLoop()
	}
	q.wg.Add(1)
	go q.recoverLoop()
	q.wg.Add(1)
	go q.cleanerLoop()
}

// pollInterval 返回安全的轮询周期：time.NewTicker 对非正周期 panic。
// 配置层已钳制，这里兜底直接构造 QueueConfig 的调用方（测试/嵌入场景）。
func (q *QueueService) pollInterval() time.Duration {
	if q.cfg.PollInterval <= 0 {
		return time.Second
	}
	return q.cfg.PollInterval
}

// renewInterval 返回续租心跳周期（ClaimTTL/3，且不小于 1s）：ClaimTTL 为 0
// 或负数时 time.NewTicker 会 panic，而该 ticker 建在 goroutine 内——goroutine
// 的 panic 不会被 process 的 recover 捕获，会直接崩掉整个进程。
func (q *QueueService) renewInterval() time.Duration {
	if q.cfg.ClaimTTL <= 0 {
		return time.Second
	}
	if d := q.cfg.ClaimTTL / 3; d >= time.Second {
		return d
	}
	return time.Second
}

// recoverInterval 陈旧认领恢复周期（ClaimTTL/4，且不小于 1s）。
func (q *QueueService) recoverInterval() time.Duration {
	if q.cfg.ClaimTTL <= 0 {
		return time.Second
	}
	if d := q.cfg.ClaimTTL / 4; d >= time.Second {
		return d
	}
	return time.Second
}

// safeClaimTTL 返回用于陈旧认领判定的 TTL：非正值会让
// `claimed_at < NOW() - INTERVAL 0 SECOND` 变成「刚认领即视为陈旧」，
// 进而重复发送；此处回退到默认 120s。
func (q *QueueService) safeClaimTTL() time.Duration {
	if q.cfg.ClaimTTL <= 0 {
		return 120 * time.Second
	}
	return q.cfg.ClaimTTL
}

func (q *QueueService) Stop() { q.StopWithTimeout(0) }

// StopWithTimeout 停止队列：关闭 stopCh 并等待 worker 退出；d<=0 无限等待，
// d>0 时超时记录日志强制返回（防止 worker 卡在发送导致进程挂住不退）。幂等。
func (q *QueueService) StopWithTimeout(d time.Duration) {
	q.stopOnce.Do(func() { close(q.stopCh) })
	done := make(chan struct{})
	go func() { q.wg.Wait(); close(done) }()
	if d <= 0 {
		<-done
		return
	}
	select {
	case <-done:
	case <-time.After(d):
		log.Printf("queue: drain timeout after %s, forcing exit", d)
	}
}

// Enqueue 落库入队。dedupeKey 非空时保证相同键只入队一次（cron 用）；
// webhook 传空串（UNIQUE 列允许多个 NULL）。tr 记录触发来源，随 job 落库，
// 发送时写入日志。返回 job id。
func (q *QueueService) Enqueue(taskID int64, vars map[string]string, dedupeKey string, tr Trigger) (int64, error) {
	task, err := q.taskRepo.GetByID(taskID)
	if err != nil {
		return 0, err
	}
	if !task.Enabled {
		return 0, errTaskDisabled
	}
	varsJSON := "null"
	if len(vars) > 0 {
		b, err := json.Marshal(vars)
		if err != nil {
			return 0, err
		}
		varsJSON = string(b)
	}
	job := &model.SendJob{TaskID: taskID, VarsJSON: varsJSON, Status: "pending", DedupeKey: dedupeKey,
		TriggerType: tr.Type, TriggerBy: tr.By, TriggerIP: tr.IP}
	if err := q.jobRepo.Create(job); err != nil {
		return 0, err
	}
	if task.TriggerType == "cron" && task.CronExpr != "" {
		q.updateSchedule(task)
	}
	return job.ID, nil
}

// EnqueueLogRetry 把一条失败日志的定向重发入队（校验日志为失败、任务存在启用）。
func (q *QueueService) EnqueueLogRetry(logID int64, tr Trigger) (int64, error) {
	l, err := q.logRepo.GetByID(logID)
	if err != nil {
		return 0, err
	}
	if l.Status != "failed" {
		return 0, errors.New("仅失败记录可重试")
	}
	task, err := q.taskRepo.GetByID(l.TaskID)
	if err != nil {
		return 0, err
	}
	if !task.Enabled {
		return 0, errTaskDisabled
	}
	job := &model.SendJob{TaskID: l.TaskID, LogID: logID, VarsJSON: "null", Status: "pending",
		TriggerType: tr.Type, TriggerBy: tr.By, TriggerIP: tr.IP}
	if err := q.jobRepo.Create(job); err != nil {
		return 0, err
	}
	return job.ID, nil
}

func (q *QueueService) workerLoop() {
	defer q.wg.Done()
	ticker := time.NewTicker(q.pollInterval())
	defer ticker.Stop()
	for {
		select {
		case <-q.stopCh:
			return
		case <-ticker.C:
			jobs, err := q.jobRepo.Claim(q.instanceID, 1)
			if err != nil {
				log.Printf("queue: claim: %v", err)
				continue
			}
			for _, j := range jobs {
				q.process(j)
			}
		}
	}
}

func (q *QueueService) process(j *model.SendJob) {
	// 续租心跳：长发送（多接收人 SMTP）可能超过 ClaimTTL，不续租会被
	// RecoverStale 误判崩溃并交给其他实例重复发送。停止续租后仍有
	// ClaimTTL/2 的宽限，正常短任务无感知。
	stopRenew := make(chan struct{})
	var renewWG sync.WaitGroup
	renewWG.Add(1)
	go func() {
		defer renewWG.Done()
		// 续租协程内的 panic 不会传到 process 的 recover：必须自带兜底，
		// 否则非法 ClaimTTL（time.NewTicker(0)）会直接崩掉整个进程。
		defer func() {
			if r := recover(); r != nil {
				log.Printf("queue: renew goroutine panic for job %d: %v", j.ID, r)
			}
		}()
		t := time.NewTicker(q.renewInterval())
		defer t.Stop()
		for {
			select {
			case <-stopRenew:
				return
			case <-t.C:
				if err := q.jobRepo.RenewClaim(j.ID, q.instanceID); err != nil {
					log.Printf("queue: renew claim job %d: %v", j.ID, err)
				}
			}
		}
	}()
	// lost 标记认领是否在处理期间被接管（续租失败/超时）：此时 MarkDone/MarkFailed
	// 的 CAS 都不会命中，后续状态更新自然失效，仅需避免覆盖任务运行时间。
	completed := false
	defer func() {
		close(stopRenew)
		renewWG.Wait()
		if r := recover(); r != nil && !completed {
			// 单次 panic 不应杀死 worker 协程：记录并按一次失败处理（计入重试上限）。
			log.Printf("queue: panic processing job %d: %v", j.ID, r)
			_, _ = q.jobRepo.MarkFailed(j.ID, q.instanceID, fmt.Sprintf("panic: %v", r), q.cfg.MaxAttempts, q.cfg.RetryBackoff)
		}
	}()
	// 日志定向重发：单次尝试，完成即终止（不叠加队列退避）。
	if j.LogID > 0 {
		tr := Trigger{Type: j.TriggerType, By: j.TriggerBy, IP: j.TriggerIP}
		if err := q.ns.ResendLog(j.LogID, tr); err != nil {
			log.Printf("queue: log retry %d failed: %v", j.LogID, err)
		}
		_, _ = q.jobRepo.MarkDone(j.ID, q.instanceID)
		return
	}
	task, err := q.taskRepo.GetByID(j.TaskID)
	if err != nil {
		// 仅「任务已删除」视为无内容可发；瞬时 DB 故障回 pending 由接管机制
		// 重试，避免一次连接抖动就静默吞掉一条通知。
		if errors.Is(err, repository.ErrNotFound) {
			_, _ = q.jobRepo.MarkDone(j.ID, q.instanceID)
			return
		}
		log.Printf("queue: load task %d for job %d: %v", j.TaskID, j.ID, err)
		_, _ = q.jobRepo.MarkFailed(j.ID, q.instanceID, "transient error: "+err.Error(), q.cfg.MaxAttempts, q.cfg.RetryBackoff)
		return
	}
	if !task.Enabled {
		_, _ = q.jobRepo.MarkDone(j.ID, q.instanceID) // 停用即停止发送
		return
	}
	var vars map[string]string
	if err := json.Unmarshal([]byte(j.VarsJSON), &vars); err != nil {
		// JSON 损坏属持久性数据问题，重试无意义：直接终止并留痕。
		log.Printf("queue: job %d vars_json invalid: %v", j.ID, err)
		_, _ = q.jobRepo.MarkFailed(j.ID, q.instanceID, "vars_json invalid: "+err.Error(), 1, nil)
		return
	}
	// Attempt 为本次尝试序号（j.Attempts 是已失败次数：首次=0，重试1次后=1，…），
	// 供 SendTask 写入日志 retry_count。
	tr := Trigger{Type: j.TriggerType, By: j.TriggerBy, IP: j.TriggerIP, Attempt: j.Attempts}
	// 重试时跳过已成功目标（done_targets）：只重发上次失败的渠道/接收人，
	// 已成功渠道不重复推送。SendTask 返回本次成功的目标，与已有记录合并持久化。
	skip := targetSet(q.jobRepo.DoneTargets(j))
	done, err := q.ns.SendTask(j.TaskID, vars, tr, skip)
	if err != nil {
		// 先合并持久化本次成功目标再标记失败：即使 MarkFailed 后被接管，
		// 下次重试（本实例或其它实例）都能看到最新进度，不会重复发送成功渠道。
		if len(done) > 0 {
			if _, aerr := q.jobRepo.AddDoneTargets(j.ID, q.instanceID, j.DoneTargets, done); aerr != nil {
				log.Printf("queue: add done targets job %d: %v", j.ID, aerr)
			}
		}
		_, _ = q.jobRepo.MarkFailed(j.ID, q.instanceID, err.Error(), q.cfg.MaxAttempts, q.cfg.RetryBackoff)
		return
	}
	ok, err := q.jobRepo.MarkDone(j.ID, q.instanceID)
	if err != nil {
		log.Printf("queue: mark done job %d: %v", j.ID, err)
	}
	completed = ok
	if !ok {
		// 认领已被接管：发送结果由接管方裁决，本实例不更新任务运行时间。
		return
	}
	now := time.Now()
	_ = q.taskRepo.SetLastRunAt(j.TaskID, now)
}

// targetSet 把目标键列表转成集合（SendTask 按 O(1) 查表跳过已成功目标）。
func targetSet(keys []string) map[string]bool {
	if len(keys) == 0 {
		return nil
	}
	m := make(map[string]bool, len(keys))
	for _, k := range keys {
		m[k] = true
	}
	return m
}

// recoverLoop 周期性把认领超时（认领实例崩溃）的 job 放回 pending 供接管。
func (q *QueueService) recoverLoop() {
	defer q.wg.Done()
	interval := q.recoverInterval()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-q.stopCh:
			return
		case <-ticker.C:
			if _, err := q.jobRepo.RecoverStale(q.safeClaimTTL(), q.cfg.MaxAttempts, q.cfg.RetryBackoff); err != nil {
				log.Printf("queue: recover stale: %v", err)
			}
		}
	}
}

// cleanerLoop 每日清理过期的发送日志与已完成 job。
func (q *QueueService) cleanerLoop() {
	defer q.wg.Done()
	q.cleanup()
	ticker := time.NewTicker(24 * time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-q.stopCh:
			return
		case <-ticker.C:
			q.cleanup()
		}
	}
}

func (q *QueueService) cleanup() {
	if n, err := q.logRepo.CleanupOlderThan(q.cfg.LogRetentionDays); err != nil {
		log.Printf("queue: cleanup task_logs: %v", err)
	} else if n > 0 {
		log.Printf("queue: cleaned %d task_logs (older than %dd)", n, q.cfg.LogRetentionDays)
	}
	if n, err := q.jobRepo.CleanupDoneOlderThan(q.cfg.JobRetentionDays); err != nil {
		log.Printf("queue: cleanup send_jobs: %v", err)
	} else if n > 0 {
		log.Printf("queue: cleaned %d send_jobs (done/failed older than %dd)", n, q.cfg.JobRetentionDays)
	}
	if q.cfg.AuditRetentionDays > 0 {
		if n, err := q.auditRepo.CleanupOlderThan(q.cfg.AuditRetentionDays); err != nil {
			log.Printf("queue: cleanup audit_logs: %v", err)
		} else if n > 0 {
			log.Printf("queue: cleaned %d audit_logs (older than %dd)", n, q.cfg.AuditRetentionDays)
		}
	}
	if n, err := q.rateLimit.Cleanup(24 * time.Hour); err != nil {
		log.Printf("queue: cleanup rate_limits: %v", err)
	} else if n > 0 {
		log.Printf("queue: cleaned %d rate_limits rows", n)
	}
}

// updateSchedule 入队时更新 cron 任务的 last_run_at / next_run_at（修复死字段）。
// 用农历感知解析器：@lunar 表达式 ParseStandard 解析不了，曾导致 next_run_at 一直为空。
func (q *QueueService) updateSchedule(task *model.Task) {
	now := time.Now()
	next := scheduler.NextRun(task.CronExpr, now, nil)
	if next.IsZero() {
		return // 入队路径表达式必然合法（保存时已校验），防御性保留旧值
	}
	_ = q.taskRepo.UpdateSchedule(task.ID, &now, &next)
}

// RefreshNextRun 只重算 next_run_at（不动 last_run_at）：任务创建/修改、启动自愈时调用。
// 表达式解析失败（含历史脏数据：如 5 段里塞年份）→ 清空 next_run_at，
// 避免列表残留旧值、看起来"任务会触发"而实际调度器根本没注册。
func (q *QueueService) RefreshNextRun(task *model.Task) {
	next := scheduler.NextRun(task.CronExpr, time.Now(), nil)
	if next.IsZero() {
		_ = q.taskRepo.UpdateSchedule(task.ID, nil, nil)
		return
	}
	_ = q.taskRepo.UpdateSchedule(task.ID, nil, &next)
}
