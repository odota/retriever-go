package server

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"math/rand/v2"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/odota/retriever-go/internal/config"
	"github.com/odota/retriever-go/internal/proto"
	"github.com/odota/retriever-go/internal/steam"
	protoembed "github.com/odota/retriever-go/proto"
)

const (
	dotaAppID         uint32 = 570
	matchesPerAccount int64  = 100
)

// GCClient is the subset of steam.Client used by the HTTP handlers.
type GCClient interface {
	SteamID() string
	PublicIP() string
	SendToGC(appid uint32, msgType uint32, protoBufHeader map[string]any, payload []byte, cb steam.GCJobHandler)
	GetAliases(ctx context.Context, userSteamIDs []string) (map[string][]steam.AliasEntry, error)
}

// Retriever serves HTTP endpoints backed by a pool of Steam GC clients.
type Retriever struct {
	cfg       *config.Config
	startTime time.Time

	eGCBaseClientMsg           *proto.Enum
	eDOTAGCMsg                 *proto.Enum
	cMsgClientToGCGetProfile   *proto.Type
	cMsgDOTAProfileCard        *proto.Type
	cMsgGCMatchDetailsRequest  *proto.Type
	cMsgGCMatchDetailsResponse *proto.Type

	mu                   sync.RWMutex
	clientMap            map[string]GCClient
	matchAttempts        map[string]int
	failedLogin          map[string]string
	publicIP             string
	lastMatchRequestTime time.Time

	matchRequests    atomic.Int64
	matchSuccesses   atomic.Int64
	profileRequests  atomic.Int64
	profileSuccesses atomic.Int64
	aliasRequests    atomic.Int64
	aliasSuccesses   atomic.Int64
	shuttingDown     atomic.Bool

	httpServer    *http.Server
	heartbeatStop chan struct{}
	shutdownOnce  sync.Once
	onShutdown    func()
}

// New creates a Retriever instance with embedded Dota 2 GC protobuf descriptors.
func New(cfg *config.Config) (*Retriever, error) {
	root, err := proto.FromJSONBytes(protoembed.RetrieverJSON)
	if err != nil {
		return nil, fmt.Errorf("parse retriever proto: %w", err)
	}
	eGCBaseClientMsg, err := root.LookupEnum("EGCBaseClientMsg")
	if err != nil {
		return nil, err
	}
	eDOTAGCMsg, err := root.LookupEnum("EDOTAGCMsg")
	if err != nil {
		return nil, err
	}
	getProfile, err := root.LookupType("CMsgClientToGCGetProfileCard")
	if err != nil {
		return nil, err
	}
	profileCard, err := root.LookupType("CMsgDOTAProfileCard")
	if err != nil {
		return nil, err
	}
	matchReq, err := root.LookupType("CMsgGCMatchDetailsRequest")
	if err != nil {
		return nil, err
	}
	matchResp, err := root.LookupType("CMsgGCMatchDetailsResponse")
	if err != nil {
		return nil, err
	}

	r := &Retriever{
		cfg:                        cfg,
		startTime:                  time.Now(),
		eGCBaseClientMsg:           eGCBaseClientMsg,
		eDOTAGCMsg:                 eDOTAGCMsg,
		cMsgClientToGCGetProfile:   getProfile,
		cMsgDOTAProfileCard:        profileCard,
		cMsgGCMatchDetailsRequest:  matchReq,
		cMsgGCMatchDetailsResponse: matchResp,
		clientMap:                  make(map[string]GCClient),
		matchAttempts:              make(map[string]int),
		failedLogin:                make(map[string]string),
		heartbeatStop:              make(chan struct{}),
	}
	r.httpServer = &http.Server{
		Addr:    ":" + cfg.Port,
		Handler: r,
	}
	return r, nil
}

// Start launches the HTTP server, heartbeat loop, and Steam account logins.
func (r *Retriever) Start(ctx context.Context) error {
	go r.heartbeatLoop()
	go r.startLogOns(ctx)

	log.Printf("[RETRIEVER] listening on %s", r.cfg.Port)
	err := r.httpServer.ListenAndServe()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// SelfDestruct gracefully shuts down the HTTP server and stops the heartbeat.
func (r *Retriever) SelfDestruct() {
	r.shutdownOnce.Do(func() {
		r.shuttingDown.Store(true)
		close(r.heartbeatStop)
		log.Println("shutting down")
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = r.httpServer.Shutdown(ctx)
		if r.onShutdown != nil {
			r.onShutdown()
		}
	})
}

// RegisterClient adds a ready GCClient (primarily for testing).
func (r *Retriever) RegisterClient(accountName string, client GCClient) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.clientMap[accountName] = client
	if ip := client.PublicIP(); ip != "" {
		r.publicIP = ip
	}
}

func (r *Retriever) getMatchRequestInterval(numReady int) time.Duration {
	if numReady < 1 {
		numReady = 1
	}
	ms := math.Max(1000.0/float64(numReady), 250.0)
	return time.Duration(ms * float64(time.Millisecond))
}

func (r *Retriever) readyKeys() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	keys := make([]string, 0, len(r.clientMap))
	for k := range r.clientMap {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func (r *Retriever) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	path := req.URL.Path

	if path == "/" {
		r.mu.RLock()
		numReady := len(r.clientMap)
		failed := make(map[string]string, len(r.failedLogin))
		for k, v := range r.failedLogin {
			failed[k] = v
		}
		r.mu.RUnlock()

		hostname, _ := os.Hostname()
		data := map[string]any{
			"matchRequests":    r.matchRequests.Load(),
			"matchSuccesses":   r.matchSuccesses.Load(),
			"uptime":           time.Since(r.startTime).Seconds(),
			"osUptime":         getOSUptime(),
			"hostname":         hostname,
			"numReadyAccounts": numReady,
			"failedLogin":      failed,
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(data)
		return
	}

	if path == "/healthz" {
		_, _ = w.Write([]byte("ok"))
		return
	}

	if r.shuttingDown.Load() {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("shutting down"))
		return
	}

	if r.cfg.RetrieverSecret != "" && r.cfg.RetrieverSecret != req.URL.Query().Get("key") {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte("invalid key"))
		return
	}

	keys := r.readyKeys()
	if len(keys) == 0 {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("not ready"))
		return
	}

	matchInterval := r.getMatchRequestInterval(len(keys))
	log.Printf(
		"numReady: %d, matches: %d/%d, profiles: %d/%d, aliases: %d/%d, uptime: %.2f, matchRequestDelay: %d",
		len(keys),
		r.matchSuccesses.Load(),
		r.matchRequests.Load(),
		r.profileSuccesses.Load(),
		r.profileRequests.Load(),
		r.aliasSuccesses.Load(),
		r.aliasRequests.Load(),
		time.Since(r.startTime).Seconds(),
		matchInterval.Milliseconds(),
	)

	switch {
	case strings.HasPrefix(path, "/profile"):
		r.handleProfile(w, req, keys)
	case strings.HasPrefix(path, "/match"):
		r.handleMatch(w, req, keys, matchInterval)
	case strings.HasPrefix(path, "/aliases"):
		r.handleAliases(w, req, keys)
	default:
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte("not found"))
	}
}

func pathSegment(path string, idx int) string {
	parts := strings.Split(path, "/")
	if idx < len(parts) {
		return parts[idx]
	}
	return ""
}

func (r *Retriever) handleProfile(w http.ResponseWriter, req *http.Request, keys []string) {
	accountIDStr := pathSegment(req.URL.Path, 2)
	accountID, _ := strconv.ParseUint(accountIDStr, 10, 32)

	rKey := keys[rand.IntN(len(keys))]
	r.mu.RLock()
	client := r.clientMap[rKey]
	r.mu.RUnlock()
	if client == nil {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("not ready"))
		return
	}

	r.profileRequests.Add(1)
	payload, err := r.cMsgClientToGCGetProfile.Encode(map[string]any{
		"account_id": uint32(accountID),
	})
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("error"))
		return
	}

	respCh := make(chan []byte, 1)
	client.SendToGC(
		dotaAppID,
		uint32(r.eDOTAGCMsg.Values["k_EMsgClientToGCGetProfileCard"]),
		nil,
		payload,
		func(_ uint32, _ uint32, body []byte) {
			cp := make([]byte, len(body))
			copy(cp, body)
			select {
			case respCh <- cp:
			default:
			}
		},
	)

	timer := time.NewTimer(4 * time.Second)
	defer timer.Stop()

	select {
	case body := <-respCh:
		profileCard, err := r.cMsgDOTAProfileCard.Decode(body)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("error"))
			return
		}
		out, err := json.Marshal(profileCard)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("error"))
			return
		}
		r.profileSuccesses.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(out)
	case <-timer.C:
		w.WriteHeader(http.StatusGatewayTimeout)
		_, _ = w.Write([]byte("timeout"))
	case <-req.Context().Done():
	}
}

func (r *Retriever) handleMatch(w http.ResponseWriter, req *http.Request, keys []string, matchInterval time.Duration) {
	now := time.Now()
	r.mu.Lock()
	if !r.lastMatchRequestTime.IsZero() && now.Sub(r.lastMatchRequestTime) < matchInterval {
		r.mu.Unlock()
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte("too many requests"))
		return
	}
	r.lastMatchRequestTime = now
	reqNum := r.matchRequests.Add(1) - 1
	rKey := keys[int(reqNum%int64(len(keys)))]
	client := r.clientMap[rKey]
	pubIP := r.publicIP
	r.matchAttempts[rKey]++
	r.mu.Unlock()

	if client == nil {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("not ready"))
		return
	}

	matchIDStr := pathSegment(req.URL.Path, 2)
	matchID, _ := strconv.ParseUint(matchIDStr, 10, 64)

	w.Header().Set("x-match-request-steamid", rKey)
	w.Header().Set("x-match-request-ip", pubIP)

	payload, err := r.cMsgGCMatchDetailsRequest.Encode(map[string]any{
		"match_id": matchID,
	})
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("error"))
		return
	}

	start := time.Now()
	respCh := make(chan []byte, 1)
	client.SendToGC(
		dotaAppID,
		uint32(r.eDOTAGCMsg.Values["k_EMsgGCMatchDetailsRequest"]),
		nil,
		payload,
		func(_ uint32, _ uint32, body []byte) {
			cp := make([]byte, len(body))
			copy(cp, body)
			select {
			case respCh <- cp:
			default:
			}
		},
	)

	timer := time.NewTimer(4 * time.Second)
	defer timer.Stop()

	select {
	case body := <-respCh:
		log.Printf("match %s: %dms", matchIDStr, time.Since(start).Milliseconds())
		matchData, err := r.cMsgGCMatchDetailsResponse.Decode(body)
		if err != nil {
			log.Printf("match %s decode error: %v", matchIDStr, err)
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("error"))
			return
		}

		resultCode, _ := matchData.GetUint32("result")
		isBlockedByValve := resultCode == 15
		isMatchNotFound := resultCode == 2
		isExtremelyOldMatch := false
		if matchMsg := matchData.GetMessage("match"); matchMsg != nil {
			gm, gmOK := matchMsg.GetInt32("game_mode")
			rs, rsOK := matchMsg.GetUint32("replay_salt")
			if gmOK && rsOK && gm == 0 && rs == 0 {
				isExtremelyOldMatch = true
			}
		}

		if isBlockedByValve || isExtremelyOldMatch || isMatchNotFound {
			reason := ""
			switch {
			case isBlockedByValve:
				reason = "Blocked by Valve (maybe community prediction match)"
			case isExtremelyOldMatch:
				reason = "Extremely old GC response format without replay salt"
			case isMatchNotFound:
				reason = "Match ID not found"
			}
			log.Printf("match %s: non-retryable reason: %s", matchIDStr, reason)
			w.Header().Set("x-match-noretry", strconv.FormatUint(uint64(resultCode), 10))
			w.Header().Set("x-noretry-reason", reason)
			w.WriteHeader(http.StatusNoContent)
			return
		}

		r.matchSuccesses.Add(1)
		r.mu.Lock()
		delete(r.matchAttempts, rKey)
		r.mu.Unlock()

		jsonBytes, err := json.Marshal(matchData)
		if err != nil {
			log.Printf("match %s marshal error: %v", matchIDStr, err)
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("error"))
			return
		}
		compressed, err := gzipBytes(jsonBytes)
		if err != nil {
			log.Printf("match %s gzip error: %v", matchIDStr, err)
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("error"))
			return
		}
		w.Header().Set("Content-Encoding", "gzip")
		_, _ = w.Write(compressed)

	case <-timer.C:
		// Respond with 204 so caller can still read request headers
		w.WriteHeader(http.StatusNoContent)
	case <-req.Context().Done():
	}
}

func (r *Retriever) handleAliases(w http.ResponseWriter, req *http.Request, keys []string) {
	rKey := keys[rand.IntN(len(keys))]
	r.mu.RLock()
	client := r.clientMap[rKey]
	r.mu.RUnlock()
	if client == nil {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("not ready"))
		return
	}

	r.aliasRequests.Add(1)
	idsParam := pathSegment(req.URL.Path, 2)
	var ids []string
	if idsParam != "" {
		ids = strings.Split(idsParam, ",")
	}

	ctx, cancel := context.WithTimeout(req.Context(), 4*time.Second)
	defer cancel()

	aliases, err := client.GetAliases(ctx, ids)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			w.WriteHeader(http.StatusGatewayTimeout)
			_, _ = w.Write([]byte("timeout"))
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(err.Error()))
		return
	}

	r.aliasSuccesses.Add(1)
	jsonBytes, err := json.Marshal(aliases)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("error"))
		return
	}
	compressed, err := gzipBytes(jsonBytes)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("error"))
		return
	}
	w.Header().Set("Content-Encoding", "gzip")
	_, _ = w.Write(compressed)
}

func (r *Retriever) heartbeatLoop() {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	httpClient := &http.Client{Timeout: 4 * time.Second}

	for {
		select {
		case <-r.heartbeatStop:
			return
		case <-ticker.C:
			r.mu.RLock()
			numReady := len(r.clientMap)
			pubIP := r.publicIP
			r.mu.RUnlock()

			shouldRestart := r.matchRequests.Load() >= int64(numReady)*matchesPerAccount ||
				(r.profileRequests.Load()-r.profileSuccesses.Load()) > 100000 ||
				numReady == 0

			if r.cfg.NodeEnv != "development" && shouldRestart && time.Since(r.startTime).Seconds() > 60 {
				r.SelfDestruct()
				return
			}

			if r.cfg.ServiceRegistryHost != "" && numReady > 0 && pubIP != "" {
				registerURL := fmt.Sprintf(
					"https://%s/register/retriever/%s?key=%s",
					r.cfg.ServiceRegistryHost,
					pubIP,
					r.cfg.RetrieverSecret,
				)
				log.Printf("registerUrl: %s", registerURL)
				go func(u string) {
					resp, err := httpClient.Post(u, "", nil)
					if err != nil {
						log.Printf("register error: %v", err)
						return
					}
					_ = resp.Body.Close()
				}(registerURL)
			}
		}
	}
}

func (r *Retriever) startLogOns(ctx context.Context) {
	var logOns []steam.LogOnDetails

	if r.cfg.ServiceRegistryHost != "" {
		httpClient := &http.Client{Timeout: 5 * time.Second}
		for len(logOns) == 0 {
			if ctx.Err() != nil || r.shuttingDown.Load() {
				return
			}
			logOnURL := fmt.Sprintf(
				"https://%s/retrieverData?key=%s&count=%d",
				r.cfg.ServiceRegistryHost,
				r.cfg.RetrieverSecret,
				r.cfg.RetrieverNumAccount,
			)
			log.Printf("logOnUrl: %s", logOnURL)
			resp, err := httpClient.Get(logOnURL)
			if err != nil {
				log.Printf("logOnUrl fetch error: %v", err)
			} else {
				if resp.StatusCode >= 200 && resp.StatusCode < 300 {
					if err := json.NewDecoder(resp.Body).Decode(&logOns); err != nil {
						log.Printf("logOnUrl decode error: %v", err)
					}
				} else {
					log.Printf("logOnUrl failed with status %d", resp.StatusCode)
				}
				_ = resp.Body.Close()
			}
			if len(logOns) == 0 {
				select {
				case <-time.After(1 * time.Second):
				case <-ctx.Done():
					return
				case <-r.heartbeatStop:
					return
				}
			}
		}
	} else {
		users := strings.Split(r.cfg.SteamUser, ",")
		passes := strings.Split(r.cfg.SteamPass, ",")
		for i, u := range users {
			u = strings.TrimSpace(u)
			if u == "" {
				continue
			}
			pass := ""
			if i < len(passes) {
				pass = strings.TrimSpace(passes[i])
			}
			logOns = append(logOns, steam.LogOnDetails{
				AccountName: u,
				Password:    pass,
			})
		}
	}

	helloMsg := uint32(r.eGCBaseClientMsg.Values["k_EMsgGCClientHello"])
	welcomeMsg := uint32(r.eGCBaseClientMsg.Values["k_EMsgGCClientWelcome"])

	for _, details := range logOns {
		d := details
		var relogMu sync.Mutex
		var relogTimer *time.Timer
		clearRelog := func() {
			relogMu.Lock()
			if relogTimer != nil {
				relogTimer.Stop()
				relogTimer = nil
			}
			relogMu.Unlock()
		}

		var client *steam.Client
		client = steam.NewClient(steam.Callbacks{
			OnLoggedOn: func() {
				log.Printf("%s: loggedOn", d.AccountName)
				if ip := client.PublicIP(); ip != "" {
					r.mu.Lock()
					r.publicIP = ip
					r.mu.Unlock()
				}
				client.GamesPlayed(dotaAppID)
				clearRelog()
				relogMu.Lock()
				relogTimer = time.AfterFunc(5*time.Second, func() {
					log.Printf("%s: relogging", d.AccountName)
					client.Relog()
				})
				relogMu.Unlock()
			},
			OnAppLaunched: func(appid uint32) {
				client.SendToGC(appid, helloMsg, nil, nil, nil)
			},
			OnReceivedFromGC: func(appid uint32, msgType uint32, payload []byte) {
				log.Printf("%s: Received message %d from GC %d with %d bytes", d.AccountName, msgType, appid, len(payload))
				if msgType == welcomeMsg {
					if client.SteamID() == "" {
						log.Printf("%s: client not connected", d.AccountName)
						return
					}
					clearRelog()
					log.Printf("%s: ready", d.AccountName)
					r.mu.Lock()
					r.clientMap[d.AccountName] = client
					r.mu.Unlock()
				}
			},
			OnSteamGuard: func(domain string) {
				clearRelog()
				r.mu.Lock()
				delete(r.clientMap, d.AccountName)
				r.failedLogin[d.AccountName] = "steamGuard"
				r.mu.Unlock()
				log.Printf("Steam Guard code needed from email ending in %s", domain)
			},
			OnDisconnected: func(eresult steam.EResult, msg string) {
				clearRelog()
				r.mu.Lock()
				delete(r.clientMap, d.AccountName)
				r.mu.Unlock()
				if msg != "" {
					log.Printf("%s: disconnected (%s: %s)", d.AccountName, eresult.String(), msg)
				} else {
					log.Printf("%s: disconnected (%s)", d.AccountName, eresult.String())
				}
			},
			OnError: func(err error) {
				clearRelog()
				r.mu.Lock()
				delete(r.clientMap, d.AccountName)
				errStr := err.Error()
				var steamErr *steam.Error
				if errors.As(err, &steamErr) {
					errStr = steamErr.EResult.String()
				}
				r.failedLogin[d.AccountName] = errStr
				r.mu.Unlock()
				log.Printf("%s: error: %v", d.AccountName, err)
			},
		})
		client.LogOn(d)
	}
}

func gzipBytes(data []byte) ([]byte, error) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	if _, err := gz.Write(data); err != nil {
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func getOSUptime() float64 {
	raw, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return 0
	}
	fields := strings.Fields(string(raw))
	if len(fields) == 0 {
		return 0
	}
	v, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return 0
	}
	return v
}
