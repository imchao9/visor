package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/imchao9/visor/server/internal/db"
	"github.com/imchao9/visor/server/internal/hub"
	"github.com/imchao9/visor/server/internal/model"
	"github.com/imchao9/visor/shared/protocol"
)

const ompServerFixtureID = "omp_00000000-0000-4000-8000-000000000001"
const ompServerFixtureModel = "google-ai-ultra/gemini-4-neon"

func TestOMPDispatchCatalogAndDecisionRouting(t *testing.T) {
	store, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	artifacts := t.TempDir()
	h := hub.New(store, artifacts)
	defer h.Close()
	srv := httptest.NewServer(NewServer(store, h, artifacts).Handler())
	defer srv.Close()

	node, err := store.CreateNodeDirect(model.Node{ID: "omp-node", Name: "Mac"}, "fixture_omp_token")
	if err != nil {
		t.Fatal(err)
	}
	sock, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+"/ws/node?token=fixture_omp_token", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer sock.Close()
	send := func(kind, reqID string, data any) {
		t.Helper()
		payload, err := json.Marshal(data)
		if err != nil {
			t.Fatal(err)
		}
		if err := sock.WriteJSON(protocol.WSEnvelope{Type: kind, ReqID: reqID, Payload: payload}); err != nil {
			t.Fatal(err)
		}
	}
	read := func(kind string, data any) protocol.WSEnvelope {
		t.Helper()
		_ = sock.SetReadDeadline(time.Now().Add(5 * time.Second))
		var msg protocol.WSEnvelope
		if err := sock.ReadJSON(&msg); err != nil {
			t.Fatal(err)
		}
		if msg.Type != kind {
			t.Fatalf("received %s instead of %s", msg.Type, kind)
		}
		if data != nil {
			if err := json.Unmarshal(msg.Payload, data); err != nil {
				t.Fatal(err)
			}
		}
		return msg
	}
	client := &http.Client{Timeout: 7 * time.Second}
	getNode := func() model.Node {
		t.Helper()
		res, err := client.Get(srv.URL + "/api/v1/nodes/" + node.ID)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var current model.Node
		if err := json.NewDecoder(res.Body).Decode(&current); err != nil || res.StatusCode != http.StatusOK {
			t.Fatalf("node readback HTTP %d: %v", res.StatusCode, err)
		}
		return current
	}
	waitNode := func(predicate func(model.Node) bool) model.Node {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if current := getNode(); predicate(current) {
				return current
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("node readback did not converge")
		return model.Node{}
	}

	project := protocol.LocalProject{ID: "omp-project", Name: "Visor", Path: "/workspace/Visor", Source: "sandbox"}
	send(protocol.MsgNodeRegister, "", protocol.NodeRegisterPayload{
		Capabilities: []string{"omp-cli", "antigravity-app"}, OMPModels: []string{"minimax/MiniMax-M2"}, Projects: []protocol.LocalProject{project},
	})
	read(protocol.MsgNodeRegistered, nil)
	if n := getNode(); !slices.Contains(n.Capabilities, "omp-cli") || !slices.Equal(n.OMPModels, []string{"minimax/MiniMax-M2"}) {
		t.Fatalf("OMP registration not exposed: %+v", n)
	}
	catalog := []string{ompServerFixtureModel, "minimax/MiniMax-M2"}
	hb := protocol.NodeHeartbeatPayload{
		OMPModels: &catalog, Status: protocol.NodeStatusIdle, Projects: []protocol.LocalProject{project},
		LocalAgents: []protocol.LocalAgentTask{{
			ID: ompServerFixtureID, Agent: protocol.ToolOMP, Transport: "acp",
			Title: "Verify the OMP session contract", Model: ompServerFixtureModel,
			Project: project.Name, ProjectID: project.ID, ProjectPath: project.Path,
			Status: "running", UpdatedAt: model.NowUnix(),
			PendingQuestions: []protocol.PendingQuestion{{RequestID: "fixture_request", Question: "Select environment", Options: []string{"staging"}}},
		}},
	}
	send(protocol.MsgNodeHeartbeat, "", hb)
	waitNode(func(n model.Node) bool { return slices.Equal(n.OMPModels, catalog) && len(n.LocalAgents) == 1 })
	hb.OMPModels = nil
	hb.CurrentSummary = "legacy heartbeat omitted the catalog"
	send(protocol.MsgNodeHeartbeat, "", hb)
	waitNode(func(n model.Node) bool {
		return n.CurrentSummary == hb.CurrentSummary && slices.Equal(n.OMPModels, catalog)
	})

	var created struct {
		Task         model.Task                     `json:"task"`
		SessionReuse *protocol.SessionReuseDecision `json:"session_reuse"`
	}
	ompHTTPJSON(t, client, http.MethodPost, srv.URL+"/api/v1/tasks", model.CreateTaskRequest{
		Title: hb.LocalAgents[0].Title, Description: hb.LocalAgents[0].Title,
		AgentTool: protocol.ToolOMP, Kind: protocol.TaskKindSingleAgent,
		Model: ompServerFixtureModel, Effort: "high", ProjectID: project.ID, WorkingDir: project.Path, NodeIDs: []string{node.ID},
	}, http.StatusCreated, &created)
	if created.SessionReuse == nil || !created.SessionReuse.Reused || created.SessionReuse.SessionID != ompServerFixtureID {
		t.Fatalf("OMP session was not reused: %+v", created.SessionReuse)
	}
	var dispatch protocol.TaskDispatchPayload
	read(protocol.MsgTaskDispatch, &dispatch)
	if dispatch.AgentTool != protocol.ToolOMP || dispatch.ConversationID != ompServerFixtureID ||
		dispatch.Model != ompServerFixtureModel || dispatch.Effort != "high" || dispatch.WorkingDir != project.Path {
		t.Fatalf("incorrect OMP dispatch: %+v", dispatch)
	}

	var resolved model.TaskConversationResolution
	ompHTTPJSON(t, client, http.MethodGet, srv.URL+"/api/v1/tasks/"+created.Task.ID+"/conversation", nil, http.StatusOK, &resolved)
	if !resolved.Available || resolved.MatchType != "exact" || resolved.Conversation == nil ||
		resolved.Conversation.Agent != protocol.ToolOMP || resolved.Conversation.Model != ompServerFixtureModel ||
		len(resolved.Conversation.PendingQuestions) != 1 || resolved.Conversation.PendingQuestions[0].RequestID != "fixture_request" {
		t.Fatalf("OMP conversation did not resolve correctly: %+v", resolved)
	}
	canonical := srv.URL + "/api/v1/nodes/" + node.ID + "/antigravity/conversations/" + ompServerFixtureID
	ompHTTPJSON(t, client, http.MethodPost, canonical+"/messages", map[string]string{
		"content": "Continue with the fixture", "model": ompServerFixtureModel, "effort": "max",
	}, http.StatusCreated, nil)
	read(protocol.MsgTaskDispatch, &dispatch)
	if dispatch.AgentTool != protocol.ToolOMP || dispatch.ConversationID != ompServerFixtureID ||
		dispatch.ExecutorType != protocol.ExecutorCLI || dispatch.WorkingDir != project.Path || dispatch.Effort != "max" {
		t.Fatalf("follow-up routed to wrong executor: %+v", dispatch)
	}

	ompHTTPJSON(t, client, http.MethodPost, canonical+"/answer", map[string]string{
		"summary_text": "staging",
	}, http.StatusBadRequest, nil)

	answers := []protocol.PendingQuestionAnswer{{QuestionIndex: 0, SelectedIndices: []int{0}}}
	payload, err := json.Marshal(protocol.AgyConvAnswerReqPayload{RequestID: "fixture_request", Answers: answers})
	if err != nil {
		t.Fatal(err)
	}
	type answerResult struct {
		body protocol.AgyConvAnswerRespPayload
		err  error
	}
	done := make(chan answerResult, 1)
	go func() {
		response, err := client.Post(canonical+"/answer", "application/json", bytes.NewReader(payload))
		result := answerResult{err: err}
		if err == nil {
			defer response.Body.Close()
			if response.StatusCode != http.StatusOK {
				result.err = fmt.Errorf("answer HTTP status %d", response.StatusCode)
			} else {
				result.err = json.NewDecoder(response.Body).Decode(&result.body)
			}
		}
		done <- result
	}()

	var answer protocol.AgyConvAnswerReqPayload
	rpc := read(protocol.MsgAgyConvAnswerReq, &answer)
	if answer.Agent != protocol.ToolOMP || answer.ConversationID != ompServerFixtureID ||
		answer.RequestID != "fixture_request" || len(answer.Answers) != 1 || !slices.Equal(answer.Answers[0].SelectedIndices, []int{0}) {
		t.Fatalf("wrong native decision payload: %+v", answer)
	}
	send(protocol.MsgAgyConvAnswerResp, rpc.ReqID, protocol.AgyConvAnswerRespPayload{
		ConversationID: answer.ConversationID, Delivered: true, Method: "acp_elicitation",
	})
	select {
	case result := <-done:
		if result.err != nil || !result.body.Delivered || result.body.Method != "acp_elicitation" {
			t.Fatalf("answer relay: %+v", result)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("answer relay timed out")
	}

	empty := []string{}
	hb.OMPModels = &empty
	send(protocol.MsgNodeHeartbeat, "", hb)
	waitNode(func(n model.Node) bool { return len(n.OMPModels) == 0 })
}

func ompHTTPJSON(t *testing.T, client *http.Client, method, url string, payload any, expectedStatus int, out any) {
	t.Helper()
	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, url, body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != expectedStatus {
		raw, _ := io.ReadAll(res.Body)
		t.Fatalf("%s status %d, want %d: %s", method, res.StatusCode, expectedStatus, raw)
	}
	if out != nil {
		if err := json.NewDecoder(res.Body).Decode(out); err != nil {
			t.Fatal(err)
		}
	}
}

func TestOMPSessionReuseAndProjectToolIsolation(t *testing.T) {
	now := model.NowUnix()
	cfg := protocol.DefaultDispatchPolicy().SessionReuse
	candidate := protocol.LocalAgentTask{
		ID: ompServerFixtureID, Agent: protocol.ToolOMP, Title: "Test session reuse", Status: "idle",
		ProjectID: "omp-project", ProjectPath: "/workspace/Visor", UpdatedAt: now,
	}
	query := SessionMatchQuery{
		AgentTool: protocol.ToolOMP, ExecutorType: protocol.ExecutorCLI, Title: candidate.Title,
		ProjectID: candidate.ProjectID, WorkingDir: candidate.ProjectPath,
	}
	if got := MatchSessionForDispatch(query, []protocol.LocalAgentTask{candidate}, cfg, now); !got.Reused || got.Agent != protocol.ToolOMP {
		t.Fatalf("OMP candidate rejected: %+v", got)
	}
	query.ExplicitConversationID, query.ForceNewSession = candidate.ID, true
	if got := MatchSessionForDispatch(query, []protocol.LocalAgentTask{candidate}, cfg, now); got.Reused || !got.ForcedNew {
		t.Fatalf("force new reused the candidate: %+v", got)
	}
	query.AgentTool, query.ForceNewSession = protocol.ToolAntigravity, false
	if got := MatchSessionForDispatch(query, nil, cfg, now); got.Reused {
		t.Fatalf("Antigravity accepted an explicit OMP session: %+v", got)
	}
	if canonicalToolKey(protocol.ToolOMP, protocol.ExecutorCLI, "") != protocol.ToolOMP {
		t.Fatal("project statistics merged OMP with another agent")
	}
	if tool, exec := normalizeRunnerToolAndExec(protocol.ToolOMP, ""); tool != protocol.ToolOMP || exec != protocol.ExecutorCLI {
		t.Fatalf("todo runner: %s %s", tool, exec)
	}
}

func TestOMPUsageStatsServerMerge(t *testing.T) {
	part := protocol.UsageStatsRespPayload{
		ByAgent: []protocol.UsageAgentStat{{Agent: protocol.ToolOMP, Sessions: 1, Tokens: protocol.UsageTokenTotals{TotalTokens: 5}}},
		ByModel: []protocol.UsageModelStat{{Agent: protocol.ToolOMP, Model: ompServerFixtureModel, Provider: "google-ai-ultra", Tokens: protocol.UsageTokenTotals{TotalTokens: 5}}},
		Daily:   []protocol.UsageDailyBucket{{Date: "2026-12-12", OMPTokens: 5, TotalTokens: 5}},
	}
	result := mergeUsageStatsPayloads("today", []protocol.UsageStatsRespPayload{part, part})
	if len(result.ByAgent) != 1 || result.ByAgent[0].Agent != protocol.ToolOMP || result.ByAgent[0].Tokens.TotalTokens != 10 ||
		len(result.ByModel) != 1 || result.ByModel[0].Provider != "google-ai-ultra" || result.ByModel[0].Tokens.TotalTokens != 10 ||
		len(result.Daily) != 1 || result.Daily[0].OMPTokens != 10 || result.Daily[0].AntigravityTokens != 0 {
		t.Fatalf("wrong merged OMP usage: %+v", result)
	}
}
