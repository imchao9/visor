package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/imchao9/visor/server/internal/db"
	"github.com/imchao9/visor/server/internal/hub"
)

func doAuthJSON(t *testing.T, method, url, bearer string, body any) *http.Response {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req, err := http.NewRequest(method, url, &buf)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func TestMultiUserClientBindingIsolationAndRevocation(t *testing.T) {
	store, err := db.Open(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	const adminKey = "inst_key_super_admin_test"
	srv := NewServerWithAuth(store, hub.New(store, ""), t.TempDir(), adminKey)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// 1. Two independent users register their own Mac nodes openly without admin key
	regA := doAuthJSON(t, "POST", ts.URL+"/api/v1/nodes/register", "", map[string]any{"name": "Alice Mac"})
	if regA.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 for Mac A register, got %d", regA.StatusCode)
	}
	var nodeA struct {
		NodeID string `json:"node_id"`
		Token  string `json:"token"`
	}
	_ = json.NewDecoder(regA.Body).Decode(&nodeA)
	regA.Body.Close()

	regB := doAuthJSON(t, "POST", ts.URL+"/api/v1/nodes/register", "", map[string]any{"name": "Bob Mac"})
	if regB.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 for Mac B register, got %d", regB.StatusCode)
	}
	var nodeB struct {
		NodeID string `json:"node_id"`
		Token  string `json:"token"`
	}
	_ = json.NewDecoder(regB.Body).Decode(&nodeB)
	regB.Body.Close()

	// 2. Mac A generates a 6-digit phone bind code using its own node token
	codeRespA := doAuthJSON(t, "POST", ts.URL+"/api/v1/node/bind-codes", nodeA.Token, nil)
	if codeRespA.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 creating bind code for Mac A, got %d", codeRespA.StatusCode)
	}
	var codeA struct {
		Code string `json:"code"`
	}
	_ = json.NewDecoder(codeRespA.Body).Decode(&codeA)
	codeRespA.Body.Close()
	if len(codeA.Code) != 6 {
		t.Fatalf("expected 6-digit code, got %q", codeA.Code)
	}

	// 3. Alice's phone redeems codeA (no prior API key)
	bindRespA := doAuthJSON(t, "POST", ts.URL+"/api/v1/clients/bind", "", map[string]any{
		"code":        codeA.Code,
		"client_id":   "phone_alice",
		"client_name": "Alice Xiaomi",
	})
	if bindRespA.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 binding Alice phone, got %d", bindRespA.StatusCode)
	}
	var bindA struct {
		ClientToken string `json:"client_token"`
		BindingID   string `json:"binding_id"`
		NodeID      string `json:"node_id"`
	}
	_ = json.NewDecoder(bindRespA.Body).Decode(&bindA)
	bindRespA.Body.Close()
	if bindA.NodeID != nodeA.NodeID || bindA.ClientToken == "" {
		t.Fatalf("unexpected bind response: %+v", bindA)
	}

	// Reusing the same 6-digit code must fail with 401
	reuseResp := doAuthJSON(t, "POST", ts.URL+"/api/v1/clients/bind", "", map[string]any{
		"code":        codeA.Code,
		"client_id":   "phone_eve",
		"client_name": "Eve Phone",
	})
	reuseResp.Body.Close()
	if reuseResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on reused bind code, got %d", reuseResp.StatusCode)
	}

	// 4. Alice's phone lists nodes -> MUST see ONLY Mac A, never Bob's Mac B
	listA := doAuthJSON(t, "GET", ts.URL+"/api/v1/nodes", bindA.ClientToken, nil)
	if listA.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 listing nodes for Alice, got %d", listA.StatusCode)
	}
	var listPayload struct {
		Nodes []struct {
			ID string `json:"id"`
		} `json:"nodes"`
	}
	_ = json.NewDecoder(listA.Body).Decode(&listPayload)
	listA.Body.Close()
	if len(listPayload.Nodes) != 1 || listPayload.Nodes[0].ID != nodeA.NodeID {
		t.Fatalf("Alice should only see Mac A (%s), got %+v", nodeA.NodeID, listPayload.Nodes)
	}

	// Alice trying to access Bob's node directly -> 403 Forbidden
	getBob := doAuthJSON(t, "GET", ts.URL+"/api/v1/nodes/"+nodeB.NodeID, bindA.ClientToken, nil)
	getBob.Body.Close()
	if getBob.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 when Alice accesses Bob's node, got %d", getBob.StatusCode)
	}

	// Alice trying admin-only endpoint -> 403 Forbidden
	adminOnly := doAuthJSON(t, "POST", ts.URL+"/api/v1/pair-codes", bindA.ClientToken, map[string]any{})
	adminOnly.Body.Close()
	if adminOnly.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for client token on admin-only endpoint, got %d", adminOnly.StatusCode)
	}

	// 5. Alice binds a second Mac (Mac B) using her existing token -> now sees both A & B
	codeRespB := doAuthJSON(t, "POST", ts.URL+"/api/v1/node/bind-codes", nodeB.Token, nil)
	var codeB struct{ Code string `json:"code"` }
	_ = json.NewDecoder(codeRespB.Body).Decode(&codeB)
	codeRespB.Body.Close()

	bindRespB := doAuthJSON(t, "POST", ts.URL+"/api/v1/clients/bind", bindA.ClientToken, map[string]any{
		"code":        codeB.Code,
		"client_id":   "phone_alice",
		"client_name": "Alice Xiaomi",
	})
	if bindRespB.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 binding second Mac, got %d", bindRespB.StatusCode)
	}
	var bindB struct {
		ClientToken string `json:"client_token"`
		BindingID   string `json:"binding_id"`
	}
	_ = json.NewDecoder(bindRespB.Body).Decode(&bindB)
	bindRespB.Body.Close()
	if bindB.ClientToken != bindA.ClientToken {
		t.Fatalf("expected existing client token to be reused across multiple Macs")
	}

	// 6. Mac A lists authorized clients & revokes Alice -> Alice loses Mac A immediately, keeps Mac B
	clientsA := doAuthJSON(t, "GET", ts.URL+"/api/v1/node/clients", nodeA.Token, nil)
	var clientsPayload struct {
		Clients []db.ClientBindingInfo `json:"clients"`
	}
	_ = json.NewDecoder(clientsA.Body).Decode(&clientsPayload)
	clientsA.Body.Close()
	if len(clientsPayload.Clients) != 1 || clientsPayload.Clients[0].ID != bindA.BindingID {
		t.Fatalf("expected Alice binding on Mac A, got %+v", clientsPayload.Clients)
	}

	revA := doAuthJSON(t, "DELETE", ts.URL+"/api/v1/node/clients/"+bindA.BindingID, nodeA.Token, nil)
	revA.Body.Close()
	if revA.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 revoking Alice from Mac A, got %d", revA.StatusCode)
	}

	getAAfter := doAuthJSON(t, "GET", ts.URL+"/api/v1/nodes/"+nodeA.NodeID, bindA.ClientToken, nil)
	getAAfter.Body.Close()
	if getAAfter.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 after Mac A revoked Alice, got %d", getAAfter.StatusCode)
	}

	getBAfter := doAuthJSON(t, "GET", ts.URL+"/api/v1/nodes/"+nodeB.NodeID, bindA.ClientToken, nil)
	getBAfter.Body.Close()
	if getBAfter.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for Mac B still bound to Alice, got %d", getBAfter.StatusCode)
	}

	// 7. Admin key still sees ALL nodes (100% backward compatible)
	listAdmin := doAuthJSON(t, "GET", ts.URL+"/api/v1/nodes", adminKey, nil)
	var adminList struct {
		Nodes []struct{ ID string `json:"id"` } `json:"nodes"`
	}
	_ = json.NewDecoder(listAdmin.Body).Decode(&adminList)
	listAdmin.Body.Close()
	if len(adminList.Nodes) != 2 {
		t.Fatalf("admin should see both nodes, got %d", len(adminList.Nodes))
	}
}
