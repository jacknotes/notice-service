package service

import (
	"database/sql"
	"errors"
	"sync"
	"testing"
	"time"

	"notice-service/internal/channel"
	"notice-service/internal/model"
	"notice-service/internal/repository"
)

var errBoom = errors.New("boom")

// sinkChan 记录发送次数与最后内容，用于断言 worker 消费结果。
type sinkChan struct {
	mu    sync.Mutex
	sends int
	last  *channel.Message
}

func (s *sinkChan) Type() string                           { return "queue-sink" }
func (s *sinkChan) ValidateConfig(map[string]string) error { return nil }
func (s *sinkChan) TestConnection(map[string]string) error { return nil }
func (s *sinkChan) Send(m *channel.Message, r *channel.Receiver) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sends++
	s.last = m
	return nil
}

func (s *sinkChan) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sends
}

// flakyChan 前 failTimes 次发送失败，之后成功。
type flakyChan struct{ failTimes int }

func (f *flakyChan) Type() string                           { return "queue-flaky" }
func (f *flakyChan) ValidateConfig(map[string]string) error { return nil }
func (f *flakyChan) TestConnection(map[string]string) error { return nil }
func (f *flakyChan) Send(m *channel.Message, r *channel.Receiver) error {
	if f.failTimes > 0 {
		f.failTimes--
		return errBoom
	}
	return nil
}

func queueCfg() QueueConfig {
	return QueueConfig{
		Workers:          2,
		PollInterval:     10 * time.Millisecond,
		MaxAttempts:      3,
		RetryBackoff:     []time.Duration{20 * time.Millisecond, 20 * time.Millisecond, 20 * time.Millisecond},
		ClaimTTL:         100 * time.Millisecond,
		LogRetentionDays: 30,
		JobRetentionDays: 30,
	}
}

// newTestQueue 建一个带 sink 渠道的队列与任务，worker 消费后 sink 会收到。
func newTestQueue(t *testing.T, cfg QueueConfig) (*QueueService, int64, *sinkChan) {
	t.Helper()
	db := testDB(t)
	// 队列测试封闭性：从空的 send_jobs 开始，避免遗留 job 被本测试的 worker 误消费。
	if _, err := db.Exec("DELETE FROM send_jobs"); err != nil {
		t.Fatal(err)
	}
	ns := NewNotificationService(db, nil)
	sink := &sinkChan{}
	ns.Instancer = func(c *model.Channel) (channel.Channel, error) { return sink, nil }
	q := NewQueueService(db, ns, cfg, "test-inst")
	uid := seedServiceUser(t, db)
	chID := seedServiceChannel(t, db, uid)
	tplID := seedServiceTemplate(t, db, uid)
	tkID := seedServiceTask(t, db, uid, chID, tplID)
	return q, tkID, sink
}

func jobStatus(t *testing.T, q *QueueService, id int64) string {
	t.Helper()
	j, err := q.jobRepo.GetByID(id)
	if err != nil {
		t.Fatal(err)
	}
	return j.Status
}

func TestEnqueueAndWorkerConsumes(t *testing.T) {
	q, tkID, sink := newTestQueue(t, queueCfg())
	q.Start()
	defer q.Stop()

	jobID, err := q.Enqueue(tkID, map[string]string{"name": "张三"}, "", Trigger{})
	if err != nil {
		t.Fatal(err)
	}
	if jobID == 0 {
		t.Fatal("job id should be set")
	}
	// 等待 worker 消费完成：job 置为 done 且 last_run_at 已更新。
	// 不能仅凭 sink 计数判断完成——Send 返回后 worker 还要 MarkDone / SetLastRunAt。
	deadline := time.Now().Add(3 * time.Second)
	var lastRun sql.NullTime
	for {
		if got := jobStatus(t, q, jobID); got == "done" {
			if err := q.db.QueryRow("SELECT last_run_at FROM tasks WHERE id=?", tkID).Scan(&lastRun); err != nil {
				t.Fatal(err)
			}
			if lastRun.Valid {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("worker should have consumed the job, status=%s", jobStatus(t, q, jobID))
		}
		time.Sleep(10 * time.Millisecond)
	}
	if sink.count() != 1 {
		t.Errorf("expected exactly 1 send, got %d", sink.count())
	}
	if !lastRun.Valid {
		t.Error("last_run_at should be set after success")
	}
}

func TestEnqueueDedupeKey(t *testing.T) {
	q, tkID, _ := newTestQueue(t, queueCfg())
	id1, err := q.Enqueue(tkID, nil, "dedupe-1", Trigger{})
	if err != nil {
		t.Fatal(err)
	}
	id2, err := q.Enqueue(tkID, nil, "dedupe-1", Trigger{})
	if err != nil {
		t.Fatal(err)
	}
	if id2 != id1 {
		t.Errorf("dedupe should return same job id, got %d and %d", id1, id2)
	}
}

func TestRetryBackoffAndEventuallySucceeds(t *testing.T) {
	db := testDB(t)
	ns := NewNotificationService(db, nil)
	// 注意：flakyChan 需跨重试共享实例，让前 2 次失败、第 3 次成功；
	// 若在闭包内新建实例则每次尝试都是全新 failTimes=2，永远失败。
	flaky := &flakyChan{failTimes: 2}
	ns.Instancer = func(c *model.Channel) (channel.Channel, error) { return flaky, nil }
	q := NewQueueService(db, ns, queueCfg(), "test-inst")
	uid := seedServiceUser(t, db)
	chID := seedServiceChannel(t, db, uid)
	tplID := seedServiceTemplate(t, db, uid)
	tkID := seedServiceTask(t, db, uid, chID, tplID)
	q.Start()
	defer q.Stop()

	jobID, err := q.Enqueue(tkID, nil, "", Trigger{})
	if err != nil {
		t.Fatal(err)
	}
	// 前 2 次失败（pending+next_retry_at），第 3 次成功 → done
	deadline := time.Now().Add(5 * time.Second)
	for {
		if got := jobStatus(t, q, jobID); got == "done" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("job should eventually succeed, status=%s", jobStatus(t, q, jobID))
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestMaxAttemptsFailed(t *testing.T) {
	db := testDB(t)
	ns := NewNotificationService(db, nil)
	ns.Instancer = func(c *model.Channel) (channel.Channel, error) { return &flakyChan{failTimes: 999}, nil }
	q := NewQueueService(db, ns, queueCfg(), "test-inst")
	uid := seedServiceUser(t, db)
	chID := seedServiceChannel(t, db, uid)
	tplID := seedServiceTemplate(t, db, uid)
	tkID := seedServiceTask(t, db, uid, chID, tplID)
	q.Start()
	defer q.Stop()

	jobID, err := q.Enqueue(tkID, nil, "", Trigger{})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		j, err := q.jobRepo.GetByID(jobID)
		if err != nil {
			t.Fatal(err)
		}
		if j.Status == "failed" {
			if j.Attempts != 3 {
				t.Errorf("attempts=%d want 3", j.Attempts)
			}
			if j.LastError == "" {
				t.Error("last_error should be set")
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("job should reach failed, status=%s", j.Status)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestStaleRecoveryReclaims(t *testing.T) {
	cfg := queueCfg()
	cfg.Workers = 0 // 不起 worker，只观察恢复循环
	q, tkID, _ := newTestQueue(t, cfg)
	q.Start()
	defer q.Stop()

	jobID, err := q.Enqueue(tkID, nil, "", Trigger{})
	if err != nil {
		t.Fatal(err)
	}
	// 模拟实例 A 认领后崩溃：认领但不处理
	jobs, err := q.jobRepo.Claim("inst-A", 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 || jobs[0].ID != jobID {
		t.Fatalf("claim should succeed, got %+v", jobs)
	}
	// 陈旧恢复（ClaimTTL=100ms，恢复间隔 25ms）→ 放回 pending
	deadline := time.Now().Add(3 * time.Second)
	for {
		j, err := q.jobRepo.GetByID(jobID)
		if err != nil {
			t.Fatal(err)
		}
		if j.Status == "pending" && j.ClaimedBy == "" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("stale job should be recovered, status=%s claimed_by=%q", j.Status, j.ClaimedBy)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestEnqueueDisabledTaskRejected(t *testing.T) {
	q, tkID, _ := newTestQueue(t, queueCfg())
	if _, err := q.db.Exec("UPDATE tasks SET enabled=0 WHERE id=?", tkID); err != nil {
		t.Fatal(err)
	}
	if _, err := q.Enqueue(tkID, nil, "", Trigger{}); err == nil {
		t.Fatal("enqueue of disabled task should error")
	}
}

func TestWorkerSkipsDisabledTask(t *testing.T) {
	q, tkID, sink := newTestQueue(t, queueCfg())
	jobID, err := q.Enqueue(tkID, nil, "", Trigger{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.db.Exec("UPDATE tasks SET enabled=0 WHERE id=?", tkID); err != nil {
		t.Fatal(err)
	}
	q.Start()
	defer q.Stop()
	deadline := time.Now().Add(3 * time.Second)
	for {
		if got := jobStatus(t, q, jobID); got == "done" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("disabled task job should be marked done, status=%s", jobStatus(t, q, jobID))
		}
		time.Sleep(10 * time.Millisecond)
	}
	if sink.count() != 0 {
		t.Errorf("disabled task should not send, sends=%d", sink.count())
	}
}

func TestQueueEnqueueLogRetry(t *testing.T) {
	db := testDB(t)
	q, taskID, _ := newTestQueue(t, queueCfg())

	// 直插一条失败日志（channel_id 无外键，用 1 即可）
	logRepo := repository.NewTaskLogRepo(db)
	fail := &model.TaskLog{TaskID: taskID, ChannelID: 1, Subject: "s", Content: "c", Status: "failed", Request: `{"address":"a@x.com"}`}
	if err := logRepo.Create(fail); err != nil {
		t.Fatal(err)
	}
	jobID, err := q.EnqueueLogRetry(fail.ID, Trigger{})
	if err != nil {
		t.Fatal(err)
	}
	j, err := q.jobRepo.GetByID(jobID)
	if err != nil {
		t.Fatal(err)
	}
	if j.LogID != fail.ID {
		t.Errorf("LogID = %d want %d", j.LogID, fail.ID)
	}
}

func TestQueueEnqueueLogRetryRejectsSuccess(t *testing.T) {
	db := testDB(t)
	q, taskID, _ := newTestQueue(t, queueCfg())
	ok := &model.TaskLog{TaskID: taskID, ChannelID: 1, Subject: "s", Content: "c", Status: "success"}
	if err := repository.NewTaskLogRepo(db).Create(ok); err != nil {
		t.Fatal(err)
	}
	if _, err := q.EnqueueLogRetry(ok.ID, Trigger{}); err == nil {
		t.Fatal("retry of a success log should be rejected")
	}
}

// blockingChan 发送时阻塞，模拟 worker 卡在下游（验证 StopWithTimeout 超时兜底）。
type blockingChan struct{ release chan struct{} }

func (b *blockingChan) Type() string                           { return "queue-block" }
func (b *blockingChan) ValidateConfig(map[string]string) error { return nil }
func (b *blockingChan) TestConnection(map[string]string) error { return nil }
func (b *blockingChan) Send(m *channel.Message, r *channel.Receiver) error {
	<-b.release
	return nil
}

func TestStopWithTimeoutForcesExit(t *testing.T) {
	db := testDB(t)
	if _, err := db.Exec("DELETE FROM send_jobs"); err != nil {
		t.Fatal(err)
	}
	ns := NewNotificationService(db, nil)
	block := make(chan struct{})
	ns.Instancer = func(c *model.Channel) (channel.Channel, error) { return &blockingChan{release: block}, nil }
	cfg := queueCfg()
	cfg.Workers = 1
	q := NewQueueService(db, ns, cfg, "test-inst")
	uid := seedServiceUser(t, db)
	chID := seedServiceChannel(t, db, uid)
	tplID := seedServiceTemplate(t, db, uid)
	tkID := seedServiceTask(t, db, uid, chID, tplID)
	q.Start()
	jobID, err := q.Enqueue(tkID, nil, "", Trigger{})
	if err != nil {
		t.Fatal(err)
	}
	// 等 worker 认领并卡在 Send
	deadline := time.Now().Add(3 * time.Second)
	for {
		j, err := q.jobRepo.GetByID(jobID)
		if err != nil {
			t.Fatal(err)
		}
		if j.Status == "claimed" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("job should be claimed, status=%s", j.Status)
		}
		time.Sleep(5 * time.Millisecond)
	}
	// StopWithTimeout 应在超时后返回（不挂住进程）
	start := time.Now()
	q.StopWithTimeout(50 * time.Millisecond)
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("StopWithTimeout hung for %v", elapsed)
	}
	// 释放阻塞，worker 完成；再次 Stop 应幂等不 panic
	close(block)
	q.Stop()
}

// TestCleanerPurgesRateLimits 验证 rate_limits 已接入每日清理（R2 §4.3）。
func TestCleanerPurgesRateLimits(t *testing.T) {
	db := testDB(t)
	if _, err := db.Exec("DELETE FROM rate_limits"); err != nil {
		t.Fatal(err)
	}
	ns := NewNotificationService(db, nil)
	q := NewQueueService(db, ns, queueCfg(), "test-inst")
	if _, err := db.Exec(
		"INSERT INTO rate_limits (bucket, window_start, count) VALUES ('webhook:old', 0, 1)"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(
		"UPDATE rate_limits SET updated_at = NOW() - INTERVAL 2 DAY WHERE bucket='webhook:old'"); err != nil {
		t.Fatal(err)
	}
	q.cleanup()
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM rate_limits WHERE bucket='webhook:old'").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("cleanup should purge stale rate_limits rows, got %d", n)
	}
}

// TestRetryCountWrittenToLogs 验证队列重试时日志 retry_count 随尝试次数递增：
// flakyChan 前 2 次失败、第 3 次成功，job 最终 done，task_logs 里应存在
// retry_count = 0、1、2 各一条（首次尝试 + 两次重试）。
func TestRetryCountWrittenToLogs(t *testing.T) {
	db := testDB(t)
	ns := NewNotificationService(db, nil)
	flaky := &flakyChan{failTimes: 2}
	ns.Instancer = func(c *model.Channel) (channel.Channel, error) { return flaky, nil }
	q := NewQueueService(db, ns, queueCfg(), "test-inst")
	uid := seedServiceUser(t, db)
	chID := seedServiceChannel(t, db, uid)
	tplID := seedServiceTemplate(t, db, uid)
	tkID := seedServiceTask(t, db, uid, chID, tplID)
	q.Start()
	defer q.Stop()

	jobID, err := q.Enqueue(tkID, nil, "", Trigger{})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		if got := jobStatus(t, q, jobID); got == "done" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("job should eventually succeed, status=%s", jobStatus(t, q, jobID))
		}
		time.Sleep(10 * time.Millisecond)
	}

	// 每次尝试写入一条日志（2 次失败 + 1 次成功），retry_count 应分别为 0、1、2。
	var counts []int
	rows, err := db.Query("SELECT retry_count FROM task_logs WHERE task_id=? ORDER BY id", tkID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var c int
		if err := rows.Scan(&c); err != nil {
			t.Fatal(err)
		}
		counts = append(counts, c)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(counts) != 3 {
		t.Fatalf("expected 3 task_logs (2 failed + 1 success), got %d: %v", len(counts), counts)
	}
	for i, want := range []int{0, 1, 2} {
		if counts[i] != want {
			t.Errorf("task_logs[%d].retry_count=%d want %d", i, counts[i], want)
		}
	}
}

// selFailChan 仅对指定接收地址失败（其余成功），模拟「部分渠道/地址失败」；
// 同时按地址记录发送次数供断言（IM 渠道地址为空串）。
type selFailChan struct {
	mu       sync.Mutex
	failAddr string
	times    int // 对 failAddr 的前 times 次发送失败
	count    map[string]int
}

func newSelFailChan(failAddr string, times int) *selFailChan {
	return &selFailChan{failAddr: failAddr, times: times, count: map[string]int{}}
}

func (s *selFailChan) Type() string                           { return "queue-selfail" }
func (s *selFailChan) ValidateConfig(map[string]string) error { return nil }
func (s *selFailChan) TestConnection(map[string]string) error { return nil }
func (s *selFailChan) Send(_ *channel.Message, r *channel.Receiver) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.count[r.Address]++
	if r.Address == s.failAddr && s.times > 0 {
		s.times--
		return errBoom
	}
	return nil
}

func (s *selFailChan) sends(addr string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.count[addr]
}

// TestRetrySkipsSucceededChannels 渠道粒度重试：多渠道任务部分失败后，
// 重试只发送失败的渠道，已成功渠道不重复推送（回归：整体重发 bug）。
func TestRetrySkipsSucceededChannels(t *testing.T) {
	db := testDB(t)
	if _, err := db.Exec("DELETE FROM send_jobs"); err != nil {
		t.Fatal(err)
	}
	ns := NewNotificationService(db, nil)
	okA := &countingChan{}                // ch-a 永远成功，记录次数
	failCh := newSelFailChan("", 1)       // ch-b 首次失败（IM 地址为空串），之后成功
	ns.Instancer = func(c *model.Channel) (channel.Channel, error) {
		if c.Name == "ch-b" {
			return failCh, nil
		}
		return okA, nil
	}
	q := NewQueueService(db, ns, queueCfg(), "test-inst")

	uid := seedServiceUser(t, db)
	chA := seedServiceChannelType(t, db, uid, "wechat")
	chB := seedServiceChannelType(t, db, uid, "dingtalk")
	// 渠道名决定 Instancer 的分流
	if _, err := db.Exec("UPDATE channels SET name='ch-a' WHERE id=?", chA); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE channels SET name='ch-b' WHERE id=?", chB); err != nil {
		t.Fatal(err)
	}
	tplID := seedServiceTemplate(t, db, uid)
	tkID := seedServiceTaskMultiChannels(t, db, uid, []int64{chA, chB}, tplID, `[]`)

	q.Start()
	defer q.Stop()
	jobID, err := q.Enqueue(tkID, nil, "", Trigger{})
	if err != nil {
		t.Fatal(err)
	}

	// 等待最终完成（首次 ch-b 失败 → 重试 1 次 → 全部成功）
	deadline := time.Now().Add(5 * time.Second)
	for {
		if got := jobStatus(t, q, jobID); got == "done" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("job should eventually succeed, status=%s", jobStatus(t, q, jobID))
		}
		time.Sleep(10 * time.Millisecond)
	}

	// ch-a 首次就成功：只能收到 1 次（重试不得重发）
	if n := okA.sends; n != 1 {
		t.Errorf("ch-a should be sent exactly once (no duplicate on retry), got %d", n)
	}
	// ch-b 首次失败、重试成功：共 2 次
	if n := failCh.sends(""); n != 2 {
		t.Errorf("ch-b should be sent exactly twice (fail then retry success), got %d", n)
	}

	// 日志留痕：ch-a 1 条 success；ch-b 1 条 failed + 1 条 success
	var nA, nBFail, nBSucc int
	if err := db.QueryRow(
		"SELECT COUNT(*) FROM task_logs WHERE task_id=? AND channel_id=? AND status='success'", tkID, chA).Scan(&nA); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(
		"SELECT COUNT(*) FROM task_logs WHERE task_id=? AND channel_id=? AND status='failed'", tkID, chB).Scan(&nBFail); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(
		"SELECT COUNT(*) FROM task_logs WHERE task_id=? AND channel_id=? AND status='success'", tkID, chB).Scan(&nBSucc); err != nil {
		t.Fatal(err)
	}
	if nA != 1 || nBFail != 1 || nBSucc != 1 {
		t.Errorf("task_logs mismatch: chA success=%d, chB failed=%d success=%d", nA, nBFail, nBSucc)
	}
}

// TestRetrySkipsSucceededEmailReceivers 邮件渠道按接收地址粒度重试：
// 部分地址失败后，重试只发失败的地址，已成功地址不重复收信。
func TestRetrySkipsSucceededEmailReceivers(t *testing.T) {
	db := testDB(t)
	if _, err := db.Exec("DELETE FROM send_jobs"); err != nil {
		t.Fatal(err)
	}
	ns := NewNotificationService(db, nil)
	failCh := newSelFailChan("b@x.com", 1) // b@x.com 首次失败
	ns.Instancer = func(c *model.Channel) (channel.Channel, error) { return failCh, nil }
	q := NewQueueService(db, ns, queueCfg(), "test-inst")

	uid := seedServiceUser(t, db)
	chID := seedServiceChannelType(t, db, uid, "email")
	tplID := seedServiceTemplate(t, db, uid)
	tkID := seedServiceTaskMultiChannels(t, db, uid, []int64{chID}, tplID, `["a@x.com","b@x.com"]`)

	q.Start()
	defer q.Stop()
	jobID, err := q.Enqueue(tkID, nil, "", Trigger{})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		if got := jobStatus(t, q, jobID); got == "done" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("job should eventually succeed, status=%s", jobStatus(t, q, jobID))
		}
		time.Sleep(10 * time.Millisecond)
	}

	// a@x.com 首次即成功：只能收到 1 次；b@x.com 失败后重试成功：共 2 次
	if n := failCh.sends("a@x.com"); n != 1 {
		t.Errorf("a@x.com should receive exactly once, got %d", n)
	}
	if n := failCh.sends("b@x.com"); n != 2 {
		t.Errorf("b@x.com should receive exactly twice (fail then retry), got %d", n)
	}
}
