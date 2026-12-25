package protocol

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestClipboardTextPreview(t *testing.T) {
	tests := []struct {
		name, text, want string
		limit            int
	}{
		{"unicode whitespace", "\t你好\n世界\u3000  café\r\n", "你好 世界 café", 120},
		{"rune boundary", "A🙂中B", "A🙂中", 3},
		{"trailing space", "bar\n  baz", "bar", 4},
		{"whitespace only", " \n\t", "", 120},
		{"zero limit", "abc", "", 0},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := ClipboardTextPreview(test.text, test.limit); got != test.want {
				t.Fatalf("preview = %q, want %q", got, test.want)
			}
		})
	}
}

func TestClipboardHashAndSafeID(t *testing.T) {
	if hash := ClipboardSHA256([]byte("abc")); hash != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
		t.Fatalf("unexpected SHA-256 %q", hash)
	}
	for _, id := range []string{"clipboard_123", "f81d4fae-7dec-11d0-a765-00a0c91e6bf6", "AZ09"} {
		if !IsSafeClipboardID(id) {
			t.Errorf("rejected %q", id)
		}
	}
	for _, id := range []string{"", ".", "..", "../a", "a/b", `a\b`, " a", "a\x00b", "a%2Fb", "汉字", strings.Repeat("a", 129)} {
		if IsSafeClipboardID(id) {
			t.Errorf("accepted %q", id)
		}
	}
}

func TestClipboardJSONContract(t *testing.T) {
	item := ClipboardItem{
		ID: "id", Kind: ClipboardKindImage, Text: "text", Preview: "preview", MimeType: "image/png",
		ImageURL: "/artifacts/clipboard/id.png", NodeImageURL: "/api/v1/node/clipboard/id/image",
		Width: 1, Height: 2, SizeBytes: 3, SHA256: "sha", SourceDevice: "android", SourceNodeID: "source",
		SourceName: "name", TargetNodeID: "target", AutoSync: true, CreatedAt: 4,
	}
	push := ClipboardPushPayload{
		Kind: item.Kind, Text: item.Text, MimeType: item.MimeType, ImageB64: "base64", Width: item.Width,
		Height: item.Height, SHA256: item.SHA256, SourceDevice: item.SourceDevice, SourceNodeID: item.SourceNodeID,
		SourceName: item.SourceName, TargetNodeID: item.TargetNodeID, AutoSync: true, AlsoPaste: true,
	}
	tests := []struct {
		value any
		keys  string
	}{
		{item, "id kind text preview mime_type image_url node_image_url width height size_bytes sha256 source_device source_node_id source_name target_node_id auto_sync created_at"},
		{ClipboardItem{}, "id kind size_bytes sha256 source_device auto_sync created_at"},
		{push, "kind text mime_type image_b64 width height sha256 source_device source_node_id source_name target_node_id auto_sync also_paste"},
		{ClipboardSyncPayload{Item: item, AlsoPaste: true}, "item also_paste"},
		{ClipboardPullReqPayload{IncludeImage: true}, "include_image"},
		{ClipboardPullRespPayload{Empty: true, Kind: item.Kind, Text: item.Text, MimeType: item.MimeType,
			ImageB64: push.ImageB64, Width: item.Width, Height: item.Height, SHA256: item.SHA256, Error: "error"},
			"empty kind text mime_type image_b64 width height sha256 error"},
		{ClipboardListResp{Items: []ClipboardItem{item}, Limit: 30}, "items limit"},
		{ClipboardClearedEvent{DeletedID: "id"}, "deleted_id"},
		{ClipboardClearedEvent{}, ""},
	}
	for _, test := range tests {
		raw, err := json.Marshal(test.value)
		if err != nil {
			t.Fatal(err)
		}
		var got map[string]json.RawMessage
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatal(err)
		}
		want := strings.Fields(test.keys)
		if len(got) != len(want) {
			t.Errorf("%T keys = %s, want %q", test.value, raw, test.keys)
		}
		for _, key := range want {
			if _, ok := got[key]; !ok {
				t.Errorf("%T missing key %q", test.value, key)
			}
		}
	}
	types := []string{MsgClipboardPush, MsgClipboardSync, MsgClipboardPullReq, MsgClipboardPullResp, EventClipboardUpdated, EventClipboardCleared}
	want := []string{"clipboard.push", "clipboard.sync", "clipboard.pull_req", "clipboard.pull_resp", "event.clipboard_updated", "event.clipboard_cleared"}
	if !reflect.DeepEqual(types, want) {
		t.Fatalf("message types = %v", types)
	}
}

func TestWebHandoff(t *testing.T) {
	for input, want := range map[string]string{"标题「https://example.org/a(b))。」口令": "https://example.org/a(b)", "javascript:https://evil": "", "--https://evil": "", "file:///bad": "", "https://user@host": "", "https://-bad.com": "", "http://x:99999": "", "https://x/a?b=1&c=2": "https://x/a?b=1&c=2"} {
		if got := FirstWebURL(input); got != want {
			t.Errorf("%q => %q", input, got)
		}
	}
	for _, v := range []any{ClipboardPushPayload{}, ClipboardSyncPayload{}, ClipboardItem{}} {
		b, _ := json.Marshal(v)
		if strings.Contains(string(b), "open_url") {
			t.Fatal("legacy payload changed")
		}
	}
}
