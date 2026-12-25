package hub

import (
	"github.com/imchao9/visor/shared/protocol"
	"testing"
)

func TestHandoffScope(t *testing.T) {
	p := protocol.ClipboardPushPayload{Kind: "text", SourceDevice: "android", TargetNodeID: "mac", Text: "标题 https://example.com。", OpenURL: "https://example.com"}
	item, _, _, e := prepareClipboardItem(p)
	if e != nil || item.OpenURL != p.OpenURL || item.Text != p.Text {
		t.Fatal(e)
	}
	for _, bad := range []string{"file:///tmp/a", "https://elsewhere.org", "--args"} {
		p.OpenURL = bad
		if _, _, _, err := prepareClipboardItem(p); err == nil {
			t.Fatal(bad)
		}
	}
}
