package service

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"notice-service/internal/crypto"
)

// testCipher 返回固定密钥的 AES-GCM cipher（TOTP 加密不变量测试用）。
func testCipher(t *testing.T) *crypto.Cipher {
	t.Helper()
	c, err := crypto.New(key32())
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func seedServiceChannel(t *testing.T, db *sql.DB, uid int64) int64 {
	t.Helper()
	return seedServiceChannelType(t, db, uid, "fake")
}

func seedServiceChannelType(t *testing.T, db *sql.DB, uid int64, typ string) int64 {
	t.Helper()
	res, err := db.Exec("INSERT INTO channels (user_id, type, name, config_json, enabled) VALUES (?, ?, 'c', '{}', 1)", uid, typ)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	t.Cleanup(func() { db.Exec("DELETE FROM channels WHERE id=?", id) })
	return id
}

func seedServiceTemplate(t *testing.T, db *sql.DB, uid int64) int64 {
	t.Helper()
	res, err := db.Exec("INSERT INTO templates (user_id, name, subject, content_md, variables) VALUES (?, 't', '会议 {{time}}', 'hi {{name}}', '[]')", uid)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	t.Cleanup(func() { db.Exec("DELETE FROM templates WHERE id=?", id) })
	return id
}

func seedServiceTask(t *testing.T, db *sql.DB, uid, chID, tplID int64) int64 {
	t.Helper()
	return seedServiceTaskWithReceivers(t, db, uid, chID, tplID, `["a@x.com"]`)
}

func seedServiceTaskWithReceivers(t *testing.T, db *sql.DB, uid, chID, tplID int64, receiversJSON string) int64 {
	t.Helper()
	return seedServiceTaskFull(t, db, uid, chID, tplID, receiversJSON, "null")
}

func seedServiceTaskWithVars(t *testing.T, db *sql.DB, uid, chID, tplID int64, receiversJSON, variablesJSON string) int64 {
	t.Helper()
	return seedServiceTaskFull(t, db, uid, chID, tplID, receiversJSON, variablesJSON)
}

func seedServiceTaskFull(t *testing.T, db *sql.DB, uid, chID, tplID int64, receiversJSON, variablesJSON string) int64 {
	t.Helper()
	apiKey := fmt.Sprintf("key-%d", time.Now().UnixNano())
	res, err := db.Exec(
		"INSERT INTO tasks (user_id, name, channel_id, template_id, trigger_type, receivers, variables, api_key, enabled) VALUES (?, 't', ?, ?, 'api', ?, ?, ?, 1)",
		uid, chID, tplID, receiversJSON, variablesJSON, apiKey)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	t.Cleanup(func() { db.Exec("DELETE FROM tasks WHERE id=?", id) })
	return id
}

// seedServiceTaskMultiChannels 建多渠道任务（channel_ids JSON 生效，用于渠道粒度重试测试）。
func seedServiceTaskMultiChannels(t *testing.T, db *sql.DB, uid int64, chIDs []int64, tplID int64, receiversJSON string) int64 {
	t.Helper()
	cids, err := json.Marshal(chIDs)
	if err != nil {
		t.Fatal(err)
	}
	apiKey := fmt.Sprintf("key-%d", time.Now().UnixNano())
	res, err := db.Exec(
		"INSERT INTO tasks (user_id, name, channel_id, channel_ids, template_id, trigger_type, receivers, variables, api_key, enabled) VALUES (?, 't', ?, ?, ?, 'api', ?, 'null', ?, 1)",
		uid, chIDs[0], string(cids), tplID, receiversJSON, apiKey)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	t.Cleanup(func() { db.Exec("DELETE FROM tasks WHERE id=?", id) })
	return id
}

// svcTestIP 服务层登录/2FA 限流测试的统一来源 IP（TEST-NET-3 文档段）。
const svcTestIP = "203.0.113.10"
