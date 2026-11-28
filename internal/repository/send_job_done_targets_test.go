package repository

import (
	"testing"

	"notice-service/internal/model"
)

// TestSendJobAddDoneTargets 渠道粒度重试：done_targets 的 CAS 写回与合并去重。
func TestSendJobAddDoneTargets(t *testing.T) {
	db := openTestDB(t)
	r := NewSendJobRepo(db)
	uid := seedUser(t, db)
	chID := seedChannel(t, db, uid)
	tplID := seedTemplate(t, db, uid)
	tk := &model.Task{UserID: uid, Name: "t", ChannelID: chID, TemplateID: tplID, TriggerType: "api", ReceiversJSON: "[]", Enabled: true}
	if err := NewTaskRepo(db).Create(tk); err != nil {
		t.Fatal(err)
	}
	j := &model.SendJob{TaskID: tk.ID, VarsJSON: "null", Status: "pending"}
	if err := r.Create(j); err != nil {
		t.Fatal(err)
	}

	// 未认领时写回不生效
	if ok, err := r.AddDoneTargets(j.ID, "inst-a", "", []string{`"c:1"`}); ok || err != nil {
		t.Fatalf("unclaimed job should reject AddDoneTargets, ok=%v err=%v", ok, err)
	}
	if _, err := r.Claim("inst-a", 5); err != nil {
		t.Fatal(err)
	}

	// 认领者写回：首次写入两个目标
	if ok, err := r.AddDoneTargets(j.ID, "inst-a", "", []string{"c:1", "e:2:a@x.com"}); !ok || err != nil {
		t.Fatalf("owner AddDoneTargets should succeed, ok=%v err=%v", ok, err)
	}
	got, _ := r.GetByID(j.ID)
	if got.DoneTargets != `["c:1","e:2:a@x.com"]` {
		t.Fatalf("done_targets = %q, want [\"c:1\",\"e:2:a@x.com\"]", got.DoneTargets)
	}

	// 再次写回：合并去重（旧目标保留 + 新目标追加）
	if ok, err := r.AddDoneTargets(j.ID, "inst-a", got.DoneTargets, []string{"e:2:a@x.com", "c:9"}); !ok || err != nil {
		t.Fatalf("second AddDoneTargets should succeed, ok=%v err=%v", ok, err)
	}
	got, _ = r.GetByID(j.ID)
	if got.DoneTargets != `["c:1","e:2:a@x.com","c:9"]` {
		t.Fatalf("merged done_targets = %q, want [\"c:1\",\"e:2:a@x.com\",\"c:9\"]", got.DoneTargets)
	}

	// DoneTargets 解析回列表
	keys := r.DoneTargets(got)
	if len(keys) != 3 || keys[0] != "c:1" || keys[2] != "c:9" {
		t.Fatalf("DoneTargets() = %v, want 3 keys", keys)
	}

	// 非认领者写回不生效（CAS 守卫）
	if ok, err := r.AddDoneTargets(j.ID, "inst-b", got.DoneTargets, []string{"c:99"}); ok || err != nil {
		t.Fatalf("non-owner AddDoneTargets should not take effect, ok=%v err=%v", ok, err)
	}
	got, _ = r.GetByID(j.ID)
	if got.DoneTargets != `["c:1","e:2:a@x.com","c:9"]` {
		t.Fatalf("done_targets changed by non-owner: %q", got.DoneTargets)
	}
}
