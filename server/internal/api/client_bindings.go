package api

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/imchao9/visor/server/internal/db"
	"github.com/imchao9/visor/server/internal/model"
	"github.com/imchao9/visor/shared/protocol"
)

type authPrincipalKey struct{}

type authPrincipal struct {
	isAdmin      bool
	allowedNodes map[string]bool
}

func withAuthPrincipal(ctx context.Context, p authPrincipal) context.Context {
	return context.WithValue(ctx, authPrincipalKey{}, p)
}

func principalFromRequest(r *http.Request) authPrincipal {
	if p, ok := r.Context().Value(authPrincipalKey{}).(authPrincipal); ok {
		return p
	}
	return authPrincipal{isAdmin: true}
}

func (p authPrincipal) canAccessNode(nodeID string) bool {
	if p.isAdmin {
		return true
	}
	return p.allowedNodes != nil && p.allowedNodes[nodeID]
}

// extractNodeIDFromPath returns the {id} segment for /api/v1/nodes/{id} and /api/v1/nodes/{id}/...
func extractNodeIDFromPath(path string) string {
	const prefix = "/api/v1/nodes/"
	if !strings.HasPrefix(path, prefix) {
		return ""
	}
	rest := strings.TrimPrefix(path, prefix)
	seg, _, _ := strings.Cut(rest, "/")
	if seg == "" || seg == "pair" || seg == "register" {
		return ""
	}
	return seg
}

type ipRateLimiter struct {
	mu      sync.Mutex
	buckets map[string][]time.Time
}

func newIPRateLimiter() *ipRateLimiter {
	return &ipRateLimiter{buckets: make(map[string][]time.Time)}
}

func (l *ipRateLimiter) allow(key string, limit int, window time.Duration) bool {
	now := time.Now()
	cutoff := now.Add(-window)
	l.mu.Lock()
	defer l.mu.Unlock()
	prev := l.buckets[key]
	kept := prev[:0]
	for _, ts := range prev {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) >= limit {
		l.buckets[key] = kept
		return false
	}
	l.buckets[key] = append(kept, now)
	return true
}

func clientRemoteIP(r *http.Request) string {
	if fwd := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); fwd != "" {
		ip, _, _ := strings.Cut(fwd, ",")
		if ip = strings.TrimSpace(ip); ip != "" {
			return ip
		}
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil && host != "" {
		return host
	}
	return strings.TrimSpace(r.RemoteAddr)
}

func (s *Server) authenticateNodeBearer(r *http.Request) (model.Node, bool) {
	token := strings.TrimPrefix(strings.TrimSpace(r.Header.Get("Authorization")), "Bearer ")
	if token == "" {
		return model.Node{}, false
	}
	node, err := s.store.AuthenticateNode(token)
	if err != nil {
		return model.Node{}, false
	}
	return node, true
}

// POST /api/v1/nodes/register — allows any new user's Mac host to self-register an isolated node.
func (s *Server) handleRegisterNodeOpen(w http.ResponseWriter, r *http.Request) {
	ip := clientRemoteIP(r)
	if !s.bindLimiter.allow("reg:"+ip, 10, 10*time.Minute) {
		writeErr(w, http.StatusTooManyRequests, "too many node registrations, please wait")
		return
	}
	var req model.PairNodeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	resp, err := s.store.RegisterNodeOpen(req)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.hub.BroadcastEvent(protocol.EventNodeUpdated, resp.NodeID, "", "", "", resp.Node)
	writeJSON(w, http.StatusCreated, resp)
}

// POST /api/v1/node/bind-codes — Mac host creates a 5-min 6-digit bind code for a phone to scan/enter.
func (s *Server) handleCreateClientBindCode(w http.ResponseWriter, r *http.Request) {
	node, ok := s.authenticateNodeBearer(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "unauthorized: invalid node token")
		return
	}
	code, err := s.store.CreateClientBindCode(node.ID, 5*time.Minute)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"code":        code.Code,
		"node_id":     code.NodeID,
		"node_name":   node.Name,
		"expires_at":  code.ExpiresAt,
		"ttl_seconds": code.TTLSeconds,
	})
}

// GET /api/v1/node/clients — Mac host lists all mobile devices authorized for this Mac.
func (s *Server) handleListNodeClients(w http.ResponseWriter, r *http.Request) {
	node, ok := s.authenticateNodeBearer(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "unauthorized: invalid node token")
		return
	}
	clients, err := s.store.ListNodeClients(node.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"node_id": node.ID,
		"clients": clients,
	})
}

// DELETE /api/v1/node/clients/{id} — Mac host revokes a specific mobile device's access.
func (s *Server) handleRevokeNodeClient(w http.ResponseWriter, r *http.Request) {
	node, ok := s.authenticateNodeBearer(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "unauthorized: invalid node token")
		return
	}
	bindingID := strings.TrimSpace(r.PathValue("id"))
	if bindingID == "" {
		writeErr(w, http.StatusBadRequest, "missing binding id")
		return
	}
	revoked, err := s.store.RevokeNodeClient(node.ID, bindingID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !revoked {
		writeErr(w, http.StatusNotFound, "binding not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"revoked": true, "id": bindingID})
}

// POST /api/v1/clients/bind — phone redeems a 6-digit bind code (QR or manual) and receives a device-scoped token.
func (s *Server) handleRedeemClientBindCode(w http.ResponseWriter, r *http.Request) {
	ip := clientRemoteIP(r)
	if !s.bindLimiter.allow("bind:"+ip, 15, 5*time.Minute) {
		writeErr(w, http.StatusTooManyRequests, "too many pairing attempts, please retry in a few minutes")
		return
	}
	var req struct {
		Code          string `json:"code"`
		ClientID      string `json:"client_id"`
		ClientName    string `json:"client_name"`
		ExistingToken string `json:"existing_token"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	existing := strings.TrimSpace(req.ExistingToken)
	if existing == "" {
		auth := strings.TrimPrefix(strings.TrimSpace(r.Header.Get("Authorization")), "Bearer ")
		if strings.HasPrefix(auth, "visor_cli_") {
			existing = auth
		}
	}
	res, err := s.store.RedeemClientBindCode(req.Code, req.ClientID, req.ClientName, existing)
	if errors.Is(err, db.ErrInvalidCode) {
		writeErr(w, http.StatusUnauthorized, "匹配码无效或已过期，请在 Mac 端刷新后重试")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	nodes := []model.Node{res.Node}
	s.hub.EnrichNodes(nodes)
	res.Node = nodes[0]
	writeJSON(w, http.StatusCreated, res)
}
