package main

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
)

// 本地逻辑验证：不访问真实服务。

func arTestStore(t *testing.T) string {
	dir := t.TempDir()
	old := rootDir
	rootDir = dir
	t.Cleanup(func() { rootDir = old })
	arStore.mu.Lock()
	arStore.done = map[string]string{}
	arStore.drySeen = map[string]string{}
	arStore.logs = nil
	arStore.mu.Unlock()
	return dir
}

func TestDryRunDoesNotBlockFormal(t *testing.T) {
	arTestStore(t)
	// 演练成功
	arStore.appendLog(AutoReserveLogEntry{Level: "success", ActivityID: "A1", DryRun: true, Message: "演练成功"})
	arStore.markDrySeen("A1")
	if arStore.isDone("A1") {
		t.Fatal("演练成功不应写入 done")
	}
	if !arStore.shouldSkip("A1", true) {
		t.Fatal("演练模式应跳过已演练成功的活动，避免重复记")
	}
	if arStore.shouldSkip("A1", false) {
		t.Fatal("正式模式不应因为演练成功而跳过")
	}
	// 正式成功
	arStore.appendLog(AutoReserveLogEntry{Level: "success", ActivityID: "A2", DryRun: false, Message: "报名成功"})
	arStore.markDone("A2", "registered")
	if !arStore.shouldSkip("A2", false) || !arStore.shouldSkip("A2", true) {
		t.Fatal("正式成功后应跳过")
	}
}

func TestSkipPermanence(t *testing.T) {
	cases := map[string]bool{
		"已报名": true, "候补中": true, "已请求加场": true, "报名已结束": true, "活动已开始": true, "活动已结束": true,
		"未到报名时间": false, "": false,
	}
	for reason, want := range cases {
		if got := arPermanentSkip(reason); got != want {
			t.Errorf("%q permanent=%v want %v", reason, got, want)
		}
	}
	// 日志 level=skip 不再自动写 done
	arTestStore(t)
	arStore.appendLog(AutoReserveLogEntry{Level: "skip", ActivityID: "B1", Message: "不可预约：未到报名时间（暂时不可约，下一轮再看）"})
	if arStore.isDone("B1") {
		t.Fatal("skip 日志不应写入 done")
	}
}

func TestMigrateOldDone(t *testing.T) {
	dir := arTestStore(t)
	_ = autoReserveEnsureDir()
	wrap := map[string]any{
		"done": map[string]string{"D1": "success", "D2": "success", "D3": "skip", "D4": "skip"},
		"logs": []AutoReserveLogEntry{
			{Level: "success", ActivityID: "D1", DryRun: true, Message: "演练成功：已组装报名请求，未真实提交（dryRun）"},
			{Level: "success", ActivityID: "D2", DryRun: false, Message: "报名成功：ok"},
			{Level: "skip", ActivityID: "D3", Message: "不可预约：未到报名时间"},
			{Level: "skip", ActivityID: "D4", Message: "不可预约：已报名"},
		},
	}
	b, _ := json.Marshal(wrap)
	_ = os.WriteFile(filepath.Join(dir, autoReserveDirName, autoReserveLogsFile), b, 0o600)
	if err := arStore.load(); err != nil {
		t.Fatal(err)
	}
	if arStore.isDone("D1") || !arStore.isDrySeen("D1") {
		t.Error("旧演练成功应从 done 移到 drySeen")
	}
	if !arStore.isDone("D2") {
		t.Error("正式成功应保留在 done")
	}
	if arStore.isDone("D3") {
		t.Error("未到报名时间应从 done 移除")
	}
	if !arStore.isDone("D4") {
		t.Error("已报名应保留在 done")
	}
}

func TestAttachmentOCRResult(t *testing.T) {
	files := []map[string]any{{"id": 1, "signType": 1}}
	out, err := arBuildAttachmentList(files, "https://x/sig.png", map[string]any{"name": "张三"})
	if err != nil {
		t.Fatal(err)
	}
	m := out[0].(map[string]any)
	if _, ok := m["ocrResult"].(map[string]any); !ok {
		t.Errorf("ocrResult 应原样带上，得到 %#v", m["ocrResult"])
	}
	out, _ = arBuildAttachmentList(files, "https://x/sig.png", "abc")
	if out[0].(map[string]any)["ocrResult"] != "abc" {
		t.Error("字符串 ocrResult 应带上")
	}
	out, _ = arBuildAttachmentList(files, "https://x/sig.png", nil)
	if out[0].(map[string]any)["ocrResult"] != "" {
		t.Error("无 ocrResult 时应为空字符串")
	}
}

func TestImageToPNG(t *testing.T) {
	im := image.NewRGBA(image.Rect(0, 0, 4, 4))
	im.Set(1, 1, color.RGBA{255, 0, 0, 255})
	var jb bytes.Buffer
	_ = jpeg.Encode(&jb, im, nil)
	pb, err := arImageToPNG(jb.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if !arIsPNG(pb) {
		t.Fatal("JPEG 应转成 PNG")
	}
	if _, err := arImageToPNG([]byte("not an image")); err == nil {
		t.Fatal("非图片应报错")
	}
}
