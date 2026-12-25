package api_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/imchao9/visor/server/internal/model"
	"github.com/imchao9/visor/shared/protocol"
)

func TestAttachmentPreviewMetaContentRangeUTF8AndSecurity(t *testing.T) {
	ts, store, _ := setupTestServer(t)

	// Setup an authorized workspace directory and an outside secret directory
	tmp := t.TempDir()
	wsDir := filepath.Join(tmp, "authorized-repo")
	secretDir := filepath.Join(tmp, "outside-secret")
	if err := os.MkdirAll(filepath.Join(wsDir, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(secretDir, 0o755); err != nil {
		t.Fatal(err)
	}

	mdContent := "# 灵镜架构方案\n\n- 支持 Markdown 预览\n- 支持代码高亮与分页\n\n```go\nfunc main() { println(\"ok\") }\n```\n"
	if err := os.WriteFile(filepath.Join(wsDir, "docs", "architecture.md"), []byte(mdContent), 0o644); err != nil {
		t.Fatal(err)
	}
	secretFile := filepath.Join(secretDir, "secrets.txt")
	if err := os.WriteFile(secretFile, []byte("TOP_SECRET_KEY"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Plant a symlink inside workspace pointing outside
	if err := os.Symlink(secretFile, filepath.Join(wsDir, "docs", "symlink_escape.md")); err != nil {
		t.Fatal(err)
	}

	// Create node & connect via WS
	_, err := store.CreateNodeDirect(model.Node{
		ID:          "node_att",
		Name:        "MacBook-Att",
		RoleTag:     "技术",
		SandboxRoot: wsDir,
		Capabilities: []string{"macos", "antigravity-cli"},
	}, "tok_att")
	if err != nil {
		t.Fatal(err)
	}
	wsBase := "ws" + strings.TrimPrefix(ts.URL, "http")
	conn, _, err := websocket.DefaultDialer.Dial(wsBase+"/ws/node?token=tok_att", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	regP, _ := json.Marshal(protocol.NodeRegisterPayload{
		Name:        "MacBook-Att",
		SandboxRoot: wsDir,
		Projects: []protocol.LocalProject{
			{ID: "p1", Name: "authorized-repo", Path: wsDir, Source: "sandbox"},
		},
	})
	regBytes, _ := json.Marshal(protocol.WSEnvelope{Type: protocol.MsgNodeRegister, Payload: regP})
	_ = conn.WriteMessage(websocket.TextMessage, regBytes)
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, _, _ = conn.ReadMessage() // node.registered

	// Create a task bound to wsDir
	createResp := postJSON(t, ts.URL+"/api/v1/tasks", model.CreateTaskRequest{
		Title:        "产出架构文档与PDF报告",
		Description:  "生成 Markdown、PDF 与日志文件",
		Kind:         protocol.TaskKindSingleAgent,
		ExecutorType: protocol.ExecutorCLI,
		WorkingDir:   wsDir,
		NodeIDs:      []string{"node_att"},
	})
	if createResp.StatusCode != http.StatusCreated {
		t.Fatalf("create task failed: %d", createResp.StatusCode)
	}
	var created struct {
		Task model.Task `json:"task"`
	}
	_ = json.NewDecoder(createResp.Body).Decode(&created)
	createResp.Body.Close()

	// Consume task.dispatch
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, rawDisp, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read dispatch: %v", err)
	}
	var dispEnv protocol.WSEnvelope
	_ = json.Unmarshal(rawDisp, &dispEnv)

	// 1. Daemon emits a Markdown file artifact, an invalid-UTF8 log file, and a PDF binary via MsgRunArtifact
	emitArt := func(name, mime, kind string, raw []byte) {
		ap, _ := json.Marshal(protocol.RunArtifactPayload{
			Name:     name,
			MimeType: mime,
			Kind:     kind,
			Stage:    "final",
			DataB64:  base64.StdEncoding.EncodeToString(raw),
		})
		envBytes, _ := json.Marshal(protocol.WSEnvelope{
			Type:      protocol.MsgRunArtifact,
			TaskID:    dispEnv.TaskID,
			SubTaskID: dispEnv.SubTaskID,
			RunID:     dispEnv.RunID,
			Payload:   ap,
		})
		if wErr := conn.WriteMessage(websocket.TextMessage, envBytes); wErr != nil {
			t.Fatalf("write artifact %s: %v", name, wErr)
		}
	}

	// Build a multi-KB UTF-8 Markdown doc (> 1024 bytes) to test pagination cleanly
	longMd := "# 详细技术设计\n\n" + strings.Repeat("这是一段用于分页测试的中文内容，包含 `Visor` 代码标识。\n", 45)
	emitArt("design_report.md", "text/markdown", protocol.ArtifactKindFile, []byte(longMd))

	// Invalid UTF-8 bytes in a log file
	badLog := append([]byte("line1 ok\nline2 bad="), 0xff, 0xfe, '\n')
	emitArt("build.log", "text/plain", protocol.ArtifactKindFile, badLog)

	// Minimal valid PDF header/body bytes
	pdfBytes := []byte("%PDF-1.4\n1 0 obj << /Type /Catalog >> endobj\n%%EOF\n0123456789ABCDEF")
	emitArt("summary.pdf", "application/pdf", protocol.ArtifactKindFile, pdfBytes)

	time.Sleep(150 * time.Millisecond)

	// Verify runs endpoint exposes attachment_id & size_bytes
	runsResp, err := http.Get(ts.URL + "/api/v1/subtasks/" + dispEnv.SubTaskID + "/runs")
	if err != nil {
		t.Fatal(err)
	}
	var runsOut struct {
		Runs []model.Run `json:"runs"`
	}
	_ = json.NewDecoder(runsResp.Body).Decode(&runsOut)
	runsResp.Body.Close()
	if len(runsOut.Runs) != 1 || len(runsOut.Runs[0].Artifacts) != 3 {
		t.Fatalf("expected 1 run with 3 artifacts, got %+v", runsOut.Runs)
	}

	artByName := map[string]model.Artifact{}
	for _, a := range runsOut.Runs[0].Artifacts {
		if a.AttachmentID == "" {
			t.Fatalf("expected attachment_id on run artifact %+v", a)
		}
		artByName[a.Name] = a
	}

	// Verify thread messages also include structured attachment metadata
	msgResp, err := http.Get(ts.URL + "/api/v1/nodes/node_att/messages?subtask_id=" + dispEnv.SubTaskID)
	if err != nil {
		t.Fatal(err)
	}
	var msgOut struct {
		Messages []model.ThreadMessage `json:"messages"`
	}
	_ = json.NewDecoder(msgResp.Body).Decode(&msgOut)
	msgResp.Body.Close()
	foundMdMsg := false
	for _, m := range msgOut.Messages {
		if m.MsgType == "artifact" && m.AttachmentID == artByName["design_report.md"].AttachmentID && len(m.Attachments) == 1 {
			foundMdMsg = true
		}
	}
	if !foundMdMsg {
		t.Fatalf("expected thread message with structured Markdown attachment, got %+v", msgOut.Messages)
	}

	// 2. Test GET /api/v1/attachments/{id}/meta for Markdown
	mdID := artByName["design_report.md"].AttachmentID
	metaResp, err := http.Get(ts.URL + "/api/v1/attachments/" + mdID + "/meta")
	if err != nil {
		t.Fatal(err)
	}
	var mdMeta model.AttachmentMeta
	_ = json.NewDecoder(metaResp.Body).Decode(&mdMeta)
	metaResp.Body.Close()
	if metaResp.StatusCode != http.StatusOK || mdMeta.PreviewKind != protocol.PreviewKindMarkdown || !mdMeta.IsText || mdMeta.SizeBytes != int64(len(longMd)) {
		t.Fatalf("unexpected md meta: status=%d meta=%+v", metaResp.StatusCode, mdMeta)
	}

	// 3. Test paginated JSON content read with clean UTF-8 rune boundaries
	p1Resp, err := http.Get(ts.URL + "/api/v1/attachments/" + mdID + "/content?format=json&offset=0&limit=1024")
	if err != nil {
		t.Fatal(err)
	}
	var page1 model.AttachmentTextContent
	_ = json.NewDecoder(p1Resp.Body).Decode(&page1)
	p1Resp.Body.Close()
	if p1Resp.StatusCode != http.StatusOK || !page1.HasMore || !page1.Truncated || page1.InvalidUTF8Replaced {
		t.Fatalf("unexpected page1: status=%d page1=%+v", p1Resp.StatusCode, page1)
	}
	p2Resp, err := http.Get(ts.URL + "/api/v1/attachments/" + mdID + "/content?format=json&offset=" + stringInt(page1.NextOffset) + "&limit=4096")
	if err != nil {
		t.Fatal(err)
	}
	var page2 model.AttachmentTextContent
	_ = json.NewDecoder(p2Resp.Body).Decode(&page2)
	p2Resp.Body.Close()
	if p2Resp.StatusCode != http.StatusOK || page2.HasMore || page1.Content+page2.Content != longMd {
		t.Fatalf("reconstructed paginated UTF-8 markdown mismatch: len=%d vs %d, hasMore=%v", len(page1.Content+page2.Content), len(longMd), page2.HasMore)
	}

	// 4. Test invalid UTF-8 replacement on build.log
	logID := artByName["build.log"].AttachmentID
	logResp, err := http.Get(ts.URL + "/api/v1/attachments/" + logID + "/content?format=json")
	if err != nil {
		t.Fatal(err)
	}
	var logOut model.AttachmentTextContent
	_ = json.NewDecoder(logResp.Body).Decode(&logOut)
	logResp.Body.Close()
	if !logOut.InvalidUTF8Replaced || !strings.Contains(logOut.Content, "\uFFFD") {
		t.Fatalf("expected invalid UTF-8 replaced with U+FFFD, got %+v", logOut)
	}

	// 5. Test HTTP Range streaming on PDF
	pdfID := artByName["summary.pdf"].AttachmentID
	rangeReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/attachments/"+pdfID+"/content", nil)
	rangeReq.Header.Set("Range", "bytes=0-7")
	rangeResp, err := http.DefaultClient.Do(rangeReq)
	if err != nil {
		t.Fatal(err)
	}
	rangeBody, _ := io.ReadAll(rangeResp.Body)
	rangeResp.Body.Close()
	if rangeResp.StatusCode != http.StatusPartialContent || string(rangeBody) != "%PDF-1.4" || !strings.HasPrefix(rangeResp.Header.Get("Content-Range"), "bytes 0-7/") {
		t.Fatalf("expected 206 partial PDF stream, got status=%d body=%q cr=%q", rangeResp.StatusCode, string(rangeBody), rangeResp.Header.Get("Content-Range"))
	}

	// 6. Test cross-task scope check rejected with 403
	scopeResp, err := http.Get(ts.URL + "/api/v1/attachments/" + mdID + "/meta?task_id=task_other")
	if err != nil {
		t.Fatal(err)
	}
	scopeResp.Body.Close()
	if scopeResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 on mismatched task_id scope, got %d", scopeResp.StatusCode)
	}

	// 7. Test workspace-relative registration & security boundaries
	// 7a. Valid workspace file inside wsDir
	wsOKResp := postJSON(t, ts.URL+"/api/v1/tasks/"+created.Task.ID+"/attachments", map[string]any{
		"workspace_path": "docs/architecture.md",
		"subtask_id":     dispEnv.SubTaskID,
	})
	if wsOKResp.StatusCode != http.StatusCreated {
		body, _ := io.ReadAll(wsOKResp.Body)
		t.Fatalf("expected 201 for valid workspace file, got %d: %s", wsOKResp.StatusCode, string(body))
	}
	var wsAtt model.Attachment
	_ = json.NewDecoder(wsOKResp.Body).Decode(&wsAtt)
	wsOKResp.Body.Close()

	wsContentResp, err := http.Get(ts.URL + "/api/v1/attachments/" + wsAtt.ID + "/content?format=json")
	if err != nil {
		t.Fatal(err)
	}
	var wsText model.AttachmentTextContent
	_ = json.NewDecoder(wsContentResp.Body).Decode(&wsText)
	wsContentResp.Body.Close()
	if wsText.Content != mdContent {
		t.Fatalf("expected workspace md content match, got %q", wsText.Content)
	}

	// 7b. Traversal ".." must be blocked (403)
	travResp := postJSON(t, ts.URL+"/api/v1/tasks/"+created.Task.ID+"/attachments", map[string]any{
		"workspace_path": "../outside-secret/secrets.txt",
		"subtask_id":     dispEnv.SubTaskID,
	})
	travResp.Body.Close()
	if travResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for .. traversal, got %d", travResp.StatusCode)
	}

	// 7c. Arbitrary absolute path must be blocked (403)
	absResp := postJSON(t, ts.URL+"/api/v1/tasks/"+created.Task.ID+"/attachments", map[string]any{
		"workspace_path": secretFile,
		"subtask_id":     dispEnv.SubTaskID,
	})
	absResp.Body.Close()
	if absResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for arbitrary absolute path, got %d", absResp.StatusCode)
	}

	// 7d. Symlink escape inside workspace must be blocked (403)
	symResp := postJSON(t, ts.URL+"/api/v1/tasks/"+created.Task.ID+"/attachments", map[string]any{
		"workspace_path": "docs/symlink_escape.md",
		"subtask_id":     dispEnv.SubTaskID,
	})
	symResp.Body.Close()
	if symResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for symlink escape, got %d", symResp.StatusCode)
	}

	// 7e. workspace-open with file:// outside authorized roots must be blocked (403)
	openBad := postJSON(t, ts.URL+"/api/v1/attachments/workspace-open", map[string]any{
		"task_id":    created.Task.ID,
		"subtask_id": dispEnv.SubTaskID,
		"path":       "file://" + secretFile,
	})
	openBad.Body.Close()
	if openBad.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 on outside file:// open, got %d", openBad.StatusCode)
	}

	// 7f. workspace-open with file:// inside authorized workspace succeeds and returns reusable attachment
	openGood := postJSON(t, ts.URL+"/api/v1/attachments/workspace-open", map[string]any{
		"task_id":    created.Task.ID,
		"subtask_id": dispEnv.SubTaskID,
		"path":       "file://" + filepath.Join(wsDir, "docs", "architecture.md") + "#L1-L5",
	})
	if openGood.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(openGood.Body)
		t.Fatalf("expected 200 on authorized file:// open, got %d: %s", openGood.StatusCode, string(body))
	}
	var openedAtt model.Attachment
	_ = json.NewDecoder(openGood.Body).Decode(&openedAtt)
	openGood.Body.Close()
	if openedAtt.ID == "" || openedAtt.PreviewKind != protocol.PreviewKindMarkdown {
		t.Fatalf("unexpected opened workspace attachment: %+v", openedAtt)
	}
}

func stringInt(v int64) string {
	return bytes.NewBufferString(jsonNumber(v)).String()
}

func jsonNumber(v int64) string {
	b, _ := json.Marshal(v)
	return string(b)
}
