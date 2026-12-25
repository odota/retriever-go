package server

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/odota/retriever-go/internal/config"
	"github.com/odota/retriever-go/internal/steam"
)

type mockGCClient struct {
	steamID  string
	publicIP string
	onGC     func(appid uint32, msgType uint32, payload []byte, cb steam.GCJobHandler)
	aliases  map[string][]steam.AliasEntry
}

func (m *mockGCClient) SteamID() string  { return m.steamID }
func (m *mockGCClient) PublicIP() string { return m.publicIP }
func (m *mockGCClient) SendToGC(appid uint32, msgType uint32, _ map[string]any, payload []byte, cb steam.GCJobHandler) {
	if m.onGC != nil {
		m.onGC(appid, msgType, payload, cb)
	}
}
func (m *mockGCClient) GetAliases(_ context.Context, _ []string) (map[string][]steam.AliasEntry, error) {
	return m.aliases, nil
}

func TestHTTPEndpoints(t *testing.T) {
	cfg := &config.Config{
		Port:            "0",
		NodeEnv:         "development",
		RetrieverSecret: "secret123",
	}
	r, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	// /healthz
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != 200 || rec.Body.String() != "ok" {
		t.Fatalf("/healthz unexpected: %d %q", rec.Code, rec.Body.String())
	}

	// Auth failure
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/profile/123?key=wrong", nil))
	if rec.Code != 403 {
		t.Fatalf("expected 403, got %d", rec.Code)
	}

	// Not ready
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/profile/123?key=secret123", nil))
	if rec.Code != 500 {
		t.Fatalf("expected 500 when no ready accounts, got %d", rec.Code)
	}

	// Register mock client
	r.RegisterClient("bot1", &mockGCClient{
		steamID:  "76561198000000001",
		publicIP: "1.2.3.4",
		onGC: func(appid uint32, msgType uint32, payload []byte, cb steam.GCJobHandler) {
			switch int32(msgType) {
			case r.eDOTAGCMsg.Values["k_EMsgClientToGCGetProfileCard"]:
				resp, _ := r.cMsgDOTAProfileCard.Encode(map[string]any{
					"account_id": uint32(120269134),
					"rank_tier":  uint32(80),
				})
				cb(appid, msgType, resp)
			case r.eDOTAGCMsg.Values["k_EMsgGCMatchDetailsRequest"]:
				reqMsg, _ := r.cMsgGCMatchDetailsRequest.Decode(payload)
				if reqMsg.GetString("match_id") == "999" {
					resp, _ := r.cMsgGCMatchDetailsResponse.Encode(map[string]any{
						"result": uint32(15),
					})
					cb(appid, msgType, resp)
					return
				}
				resp, _ := r.cMsgGCMatchDetailsResponse.Encode(map[string]any{
					"result": uint32(1),
					"match": map[string]any{
						"match_id":    uint64(1350707231),
						"duration":    uint32(2220),
						"game_mode":   int32(22),
						"replay_salt": uint32(461013615),
					},
				})
				cb(appid, msgType, resp)
			}
		},
		aliases: map[string][]steam.AliasEntry{
			"76561198048632981": {
				{Name: "howardc", NameSince: "2024-05-24T22:57:22.000Z"},
			},
		},
	})

	// /profile/:id
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/profile/120269134?key=secret123", nil))
	if rec.Code != 200 {
		t.Fatalf("/profile expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var prof map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &prof); err != nil {
		t.Fatalf("/profile invalid json: %v", err)
	}
	if prof["rank_tier"] != float64(80) {
		t.Fatalf("expected rank_tier=80, got %#v", prof["rank_tier"])
	}

	// /match/:id (gzip)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/match/1350707231?key=secret123", nil))
	if rec.Code != 200 {
		t.Fatalf("/match expected 200, got %d", rec.Code)
	}
	if rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("expected gzip Content-Encoding")
	}
	if rec.Header().Get("x-match-request-steamid") != "bot1" || rec.Header().Get("x-match-request-ip") != "1.2.3.4" {
		t.Fatalf("missing match request headers: %v", rec.Header())
	}
	gz, err := gzip.NewReader(rec.Body)
	if err != nil {
		t.Fatalf("gzip.NewReader: %v", err)
	}
	raw, _ := io.ReadAll(gz)
	_ = gz.Close()
	var matchResp map[string]any
	if err := json.Unmarshal(raw, &matchResp); err != nil {
		t.Fatalf("unmarshal match json: %v", err)
	}
	if matchResp["result"] != float64(1) {
		t.Fatalf("expected result=1, got %#v", matchResp["result"])
	}

	// Rate limit 429 on immediate second match request
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/match/999?key=secret123", nil))
	if rec.Code != 429 {
		t.Fatalf("expected 429 on rapid match request, got %d", rec.Code)
	}

	// Reset rate limit and test non-retryable 204
	r.mu.Lock()
	r.lastMatchRequestTime = r.lastMatchRequestTime.Add(-2 * 1e9)
	r.mu.Unlock()
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/match/999?key=secret123", nil))
	if rec.Code != 204 || rec.Header().Get("x-match-noretry") != "15" {
		t.Fatalf("expected 204 with x-match-noretry=15, got %d header=%q", rec.Code, rec.Header().Get("x-match-noretry"))
	}

	// /aliases/:ids
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/aliases/76561198048632981?key=secret123", nil))
	if rec.Code != 200 || rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("/aliases expected 200 gzip, got %d", rec.Code)
	}
	gz2, _ := gzip.NewReader(rec.Body)
	aliasRaw, _ := io.ReadAll(gz2)
	_ = gz2.Close()
	var aliases map[string][]steam.AliasEntry
	if err := json.Unmarshal(aliasRaw, &aliases); err != nil {
		t.Fatalf("unmarshal aliases: %v", err)
	}
	if len(aliases["76561198048632981"]) != 1 || aliases["76561198048632981"][0].Name != "howardc" {
		t.Fatalf("unexpected aliases: %#v", aliases)
	}

	// / status
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != 200 {
		t.Fatalf("/ expected 200, got %d", rec.Code)
	}
	var status map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &status); err != nil {
		t.Fatalf("/ invalid json: %v", err)
	}
	if status["numReadyAccounts"] != float64(1) || status["matchSuccesses"] != float64(1) {
		t.Fatalf("unexpected status: %#v", status)
	}
}
