package steam

import (
	"bytes"
	"compress/gzip"
	"context"
	cryptorand "crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"math/rand/v2"
	"net/http"
	"os"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/odota/retriever-go/internal/proto"
)

const (
	protoMask        uint32 = 0x80000000
	jobIDNone               = "18446744073709551615"
	protocolVersion  uint32 = 65580
	clientOSTypeW11  uint32 = 20
)

const (
	eMsgMulti                                 uint32 = 1
	eMsgServiceMethodResponse                 uint32 = 147
	eMsgServiceMethodCallFromClient           uint32 = 151
	eMsgClientHeartBeat                       uint32 = 703
	eMsgClientLogOff                          uint32 = 706
	eMsgClientLogOnResponse                   uint32 = 751
	eMsgClientLoggedOff                       uint32 = 757
	eMsgClientGamesPlayedWithDataBlob         uint32 = 5410
	eMsgClientToGC                            uint32 = 5452
	eMsgClientFromGC                          uint32 = 5453
	eMsgClientLogon                           uint32 = 5514
	eMsgClientAMGetPersonaNameHistory         uint32 = 5570
	eMsgClientAMGetPersonaNameHistoryResponse uint32 = 5571
	eMsgServiceMethodCallFromClientNonAuthed  uint32 = 9804
	eMsgClientHello                           uint32 = 9805
)

// LogOnDetails holds Steam credentials.
type LogOnDetails struct {
	AccountName string `json:"accountName"`
	Password    string `json:"password"`
}

// AliasEntry matches the JSON format returned by /aliases.
type AliasEntry struct {
	Name      string `json:"name"`
	NameSince string `json:"name_since"`
}

// GCJobHandler handles a Game Coordinator response routed by job ID.
type GCJobHandler func(appid uint32, msgType uint32, payload []byte)

type jobHandler func(body []byte, header *proto.Message)

// Callbacks defines lifecycle hooks for a Steam Client.
type Callbacks struct {
	OnLoggedOn       func()
	OnAppLaunched    func(appid uint32)
	OnReceivedFromGC func(appid uint32, msgType uint32, payload []byte)
	OnSteamGuard     func(domain string)
	OnDisconnected   func(eresult EResult, msg string)
	OnError          func(err error)
}

type steamProtos struct {
	header                        *proto.Type
	multi                         *proto.Type
	clientHello                   *proto.Type
	clientHeartBeat               *proto.Type
	clientLogOff                  *proto.Type
	clientLoggedOff               *proto.Type
	clientLogon                   *proto.Type
	clientLogonResponse           *proto.Type
	clientGamesPlayed             *proto.Type
	gcClient                      *proto.Type
	getPersonaNameHistory         *proto.Type
	getPersonaNameHistoryResponse *proto.Type
	getRsaKeyReq                  *proto.Type
	getRsaKeyResp                 *proto.Type
	beginAuthReq                  *proto.Type
	beginAuthResp                 *proto.Type
	pollAuthReq                   *proto.Type
	pollAuthResp                  *proto.Type
}

var (
	protosOnce sync.Once
	protos     steamProtos
)

func getSteamProtos() *steamProtos {
	protosOnce.Do(func() {
		root, err := proto.FromJSON(&proto.JSONNode{
			Nested: map[string]*proto.JSONNode{
				"CMsgIPAddress": {
					Fields: map[string]proto.FieldDef{
						"v4": {Type: "fixed32", ID: 1},
						"v6": {Type: "bytes", ID: 2},
					},
				},
				"CMsgProtoBufHeader": {
					Fields: map[string]proto.FieldDef{
						"steamid":          {Type: "fixed64", ID: 1},
						"client_sessionid": {Type: "int32", ID: 2},
						"routing_appid":    {Type: "uint32", ID: 3},
						"jobid_source":     {Type: "fixed64", ID: 10},
						"jobid_target":     {Type: "fixed64", ID: 11},
						"target_job_name":  {Type: "string", ID: 12},
						"eresult":          {Type: "int32", ID: 13},
						"error_message":    {Type: "string", ID: 14},
						"realm":            {Type: "uint32", ID: 32},
					},
				},
				"CMsgMulti": {
					Fields: map[string]proto.FieldDef{
						"size_unzipped": {Type: "uint32", ID: 1},
						"message_body":  {Type: "bytes", ID: 2},
					},
				},
				"CMsgClientHello": {
					Fields: map[string]proto.FieldDef{
						"protocol_version": {Type: "uint32", ID: 1},
					},
				},
				"CMsgClientHeartBeat": {
					Fields: map[string]proto.FieldDef{},
				},
				"CMsgClientLogOff": {
					Fields: map[string]proto.FieldDef{},
				},
				"CMsgClientLoggedOff": {
					Fields: map[string]proto.FieldDef{
						"eresult": {Type: "int32", ID: 1},
					},
				},
				"CMsgClientLogon": {
					Fields: map[string]proto.FieldDef{
						"protocol_version":             {Type: "uint32", ID: 1},
						"cell_id":                      {Type: "uint32", ID: 3},
						"client_language":              {Type: "string", ID: 6},
						"client_os_type":               {Type: "uint32", ID: 7},
						"should_remember_password":     {Type: "bool", ID: 8},
						"obfuscated_private_ip":        {Type: "CMsgIPAddress", ID: 11},
						"machine_id":                   {Type: "bytes", ID: 30},
						"chat_mode":                    {Type: "uint32", ID: 33},
						"machine_name":                 {Type: "string", ID: 96},
						"supports_rate_limit_response": {Type: "bool", ID: 102},
						"access_token":                 {Type: "string", ID: 108},
					},
				},
				"CMsgClientLogonResponse": {
					Fields: map[string]proto.FieldDef{
						"eresult":                              {Type: "int32", ID: 1},
						"legacy_out_of_game_heartbeat_seconds": {Type: "int32", ID: 2},
						"heartbeat_seconds":                    {Type: "int32", ID: 3},
						"cell_id":                              {Type: "uint32", ID: 7},
						"email_domain":                         {Type: "string", ID: 8},
						"public_ip":                            {Type: "CMsgIPAddress", ID: 15},
						"client_supplied_steamid":              {Type: "fixed64", ID: 20},
						"client_instance_id":                   {Type: "uint64", ID: 27},
					},
				},
				"CMsgClientGamesPlayed": {
					Fields: map[string]proto.FieldDef{
						"games_played": {Rule: "repeated", Type: "GamePlayed", ID: 1},
					},
					Nested: map[string]*proto.JSONNode{
						"GamePlayed": {
							Fields: map[string]proto.FieldDef{
								"game_id": {Type: "fixed64", ID: 2},
							},
						},
					},
				},
				"CMsgGCClient": {
					Fields: map[string]proto.FieldDef{
						"appid":   {Type: "uint32", ID: 1},
						"msgtype": {Type: "uint32", ID: 2},
						"payload": {Type: "bytes", ID: 3},
						"steamid": {Type: "fixed64", ID: 4},
					},
				},
				"CMsgClientAMGetPersonaNameHistory": {
					Fields: map[string]proto.FieldDef{
						"id_count": {Type: "int32", ID: 1},
						"Ids":      {Rule: "repeated", Type: "IdInstance", ID: 2},
					},
					Nested: map[string]*proto.JSONNode{
						"IdInstance": {
							Fields: map[string]proto.FieldDef{
								"steamid": {Type: "fixed64", ID: 1},
							},
						},
					},
				},
				"CMsgClientAMGetPersonaNameHistoryResponse": {
					Fields: map[string]proto.FieldDef{
						"responses": {Rule: "repeated", Type: "NameTableInstance", ID: 2},
					},
					Nested: map[string]*proto.JSONNode{
						"NameTableInstance": {
							Fields: map[string]proto.FieldDef{
								"eresult": {Type: "int32", ID: 1},
								"steamid": {Type: "fixed64", ID: 2},
								"names":   {Rule: "repeated", Type: "NameInstance", ID: 3},
							},
							Nested: map[string]*proto.JSONNode{
								"NameInstance": {
									Fields: map[string]proto.FieldDef{
										"name_since": {Type: "fixed32", ID: 1},
										"name":       {Type: "string", ID: 2},
									},
								},
							},
						},
					},
				},
				"CAuthentication_GetPasswordRSAPublicKey_Request": {
					Fields: map[string]proto.FieldDef{
						"account_name": {Type: "string", ID: 1},
					},
				},
				"CAuthentication_GetPasswordRSAPublicKey_Response": {
					Fields: map[string]proto.FieldDef{
						"publickey_mod": {Type: "string", ID: 1},
						"publickey_exp": {Type: "string", ID: 2},
						"timestamp":     {Type: "uint64", ID: 3},
					},
				},
				"CAuthentication_DeviceDetails": {
					Fields: map[string]proto.FieldDef{
						"device_friendly_name": {Type: "string", ID: 1},
						"platform_type":        {Type: "int32", ID: 2},
						"os_type":              {Type: "int32", ID: 3},
						"machine_id":           {Type: "bytes", ID: 6},
					},
				},
				"CAuthentication_AllowedConfirmation": {
					Fields: map[string]proto.FieldDef{
						"confirmation_type":  {Type: "int32", ID: 1},
						"associated_message": {Type: "string", ID: 2},
					},
				},
				"CAuthentication_BeginAuthSessionViaCredentials_Request": {
					Fields: map[string]proto.FieldDef{
						"account_name":         {Type: "string", ID: 2},
						"encrypted_password":   {Type: "string", ID: 3},
						"encryption_timestamp": {Type: "uint64", ID: 4},
						"remember_login":       {Type: "bool", ID: 5},
						"persistence":          {Type: "int32", ID: 7},
						"website_id":           {Type: "string", ID: 8},
						"device_details":       {Type: "CAuthentication_DeviceDetails", ID: 9},
					},
				},
				"CAuthentication_BeginAuthSessionViaCredentials_Response": {
					Fields: map[string]proto.FieldDef{
						"client_id":             {Type: "uint64", ID: 1},
						"request_id":            {Type: "bytes", ID: 2},
						"interval":              {Type: "float", ID: 3},
						"allowed_confirmations": {Rule: "repeated", Type: "CAuthentication_AllowedConfirmation", ID: 4},
						"steamid":               {Type: "uint64", ID: 5},
					},
				},
				"CAuthentication_PollAuthSessionStatus_Request": {
					Fields: map[string]proto.FieldDef{
						"client_id":  {Type: "uint64", ID: 1},
						"request_id": {Type: "bytes", ID: 2},
					},
				},
				"CAuthentication_PollAuthSessionStatus_Response": {
					Fields: map[string]proto.FieldDef{
						"new_client_id": {Type: "uint64", ID: 1},
						"refresh_token": {Type: "string", ID: 3},
						"access_token":  {Type: "string", ID: 4},
					},
				},
			},
		})
		if err != nil {
			panic(fmt.Sprintf("failed to initialize internal steam protos: %v", err))
		}
		mustLookup := func(name string) *proto.Type {
			t, err := root.LookupType(name)
			if err != nil {
				panic(err)
			}
			return t
		}
		protos = steamProtos{
			header:                        mustLookup("CMsgProtoBufHeader"),
			multi:                         mustLookup("CMsgMulti"),
			clientHello:                   mustLookup("CMsgClientHello"),
			clientHeartBeat:               mustLookup("CMsgClientHeartBeat"),
			clientLogOff:                  mustLookup("CMsgClientLogOff"),
			clientLoggedOff:               mustLookup("CMsgClientLoggedOff"),
			clientLogon:                   mustLookup("CMsgClientLogon"),
			clientLogonResponse:           mustLookup("CMsgClientLogonResponse"),
			clientGamesPlayed:             mustLookup("CMsgClientGamesPlayed"),
			gcClient:                      mustLookup("CMsgGCClient"),
			getPersonaNameHistory:         mustLookup("CMsgClientAMGetPersonaNameHistory"),
			getPersonaNameHistoryResponse: mustLookup("CMsgClientAMGetPersonaNameHistoryResponse"),
			getRsaKeyReq:                  mustLookup("CAuthentication_GetPasswordRSAPublicKey_Request"),
			getRsaKeyResp:                 mustLookup("CAuthentication_GetPasswordRSAPublicKey_Response"),
			beginAuthReq:                  mustLookup("CAuthentication_BeginAuthSessionViaCredentials_Request"),
			beginAuthResp:                 mustLookup("CAuthentication_BeginAuthSessionViaCredentials_Response"),
			pollAuthReq:                   mustLookup("CAuthentication_PollAuthSessionStatus_Request"),
			pollAuthResp:                  mustLookup("CAuthentication_PollAuthSessionStatus_Response"),
		}
	})
	return &protos
}

type cmServer struct {
	Endpoint string  `json:"endpoint"`
	Type     string  `json:"type"`
	WtdLoad  float64 `json:"wtd_load"`
}

var (
	cmCacheMu    sync.Mutex
	cmCacheList  []cmServer
	cmCacheTime  time.Time
	cmHTTPClient = &http.Client{Timeout: 10 * time.Second}
)

func getWebSocketCMServers() ([]cmServer, error) {
	cmCacheMu.Lock()
	defer cmCacheMu.Unlock()

	if len(cmCacheList) > 0 && time.Since(cmCacheTime) < 5*time.Minute {
		out := make([]cmServer, len(cmCacheList))
		copy(out, cmCacheList)
		return out, nil
	}

	resp, err := cmHTTPClient.Get("https://api.steampowered.com/ISteamDirectory/GetCMListForConnect/v1/?cmtype=websockets&format=json")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("GetCMListForConnect failed: %d", resp.StatusCode)
	}

	var parsed struct {
		Response struct {
			ServerList []cmServer `json:"serverlist"`
		} `json:"response"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, err
	}

	var servers []cmServer
	for _, s := range parsed.Response.ServerList {
		if s.Type == "websockets" && s.Endpoint != "" {
			servers = append(servers, s)
		}
	}
	if len(servers) == 0 {
		return nil, errors.New("no WebSocket CM servers returned by Steam")
	}
	sort.Slice(servers, func(i, j int) bool {
		return servers[i].WtdLoad < servers[j].WtdLoad
	})
	cmCacheList = servers
	cmCacheTime = time.Now()
	out := make([]cmServer, len(servers))
	copy(out, servers)
	return out, nil
}

func rsaEncryptPassword(password, modHex, expHex string) (string, error) {
	if len(modHex)%2 != 0 {
		modHex = "0" + modHex
	}
	if len(expHex)%2 != 0 {
		expHex = "0" + expHex
	}
	modBytes, err := hex.DecodeString(modHex)
	if err != nil {
		return "", err
	}
	expBytes, err := hex.DecodeString(expHex)
	if err != nil {
		return "", err
	}
	mod := new(big.Int).SetBytes(modBytes)
	exp := new(big.Int).SetBytes(expBytes)
	pub := &rsa.PublicKey{
		N: mod,
		E: int(exp.Int64()),
	}
	encrypted, err := rsa.EncryptPKCS1v15(cryptorand.Reader, pub, []byte(password))
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(encrypted), nil
}

func sha1Hex(input string) string {
	sum := sha1.Sum([]byte(input))
	return hex.EncodeToString(sum[:])
}

func createMachineID(seed string) []byte {
	var buf bytes.Buffer
	buf.WriteByte(0)
	buf.WriteString("MessageObject\x00")
	buf.WriteByte(1)
	buf.WriteString("BB3\x00")
	buf.WriteString(sha1Hex("bb3:" + seed))
	buf.WriteByte(0)
	buf.WriteByte(1)
	buf.WriteString("FF2\x00")
	buf.WriteString(sha1Hex("ff2:" + seed))
	buf.WriteByte(0)
	buf.WriteByte(1)
	buf.WriteString("3B3\x00")
	buf.WriteString(sha1Hex("3b3:" + seed))
	buf.WriteByte(0)
	buf.Write([]byte{8, 8})
	return buf.Bytes()
}

func intToIPv4(num uint32) string {
	return fmt.Sprintf("%d.%d.%d.%d",
		(num>>24)&0xff,
		(num>>16)&0xff,
		(num>>8)&0xff,
		num&0xff,
	)
}

// Client is a minimal Steam WebSocket CM + IAuthenticationService + GC client.
type Client struct {
	cb Callbacks

	mu             sync.Mutex
	writeMu        sync.Mutex
	ws             *websocket.Conn
	publicIP       string
	steamID        string
	sessionID      int32
	tempSteamID    string
	refreshToken   string
	machineID      []byte
	logOnDetails   *LogOnDetails
	heartbeatStop  chan struct{}
	logonTimer     *time.Timer
	reconnectTimer *time.Timer
	jobSeq         uint64
	gcJobSeq       uint64
	jobs           map[string]jobHandler
	gcJobs         map[string]GCJobHandler
	loggingOff     bool
	relogging      bool
}

// NewClient creates a new Steam client with the given lifecycle callbacks.
func NewClient(cb Callbacks) *Client {
	return &Client{
		cb:     cb,
		jobs:   make(map[string]jobHandler),
		gcJobs: make(map[string]GCJobHandler),
	}
}

// SteamID returns the logged-on SteamID64 string (or empty if not logged on).
func (c *Client) SteamID() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.steamID
}

// PublicIP returns the client's public IPv4 reported by Steam CM.
func (c *Client) PublicIP() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.publicIP
}

// LogOn starts connecting and authenticating to Steam.
func (c *Client) LogOn(details LogOnDetails) {
	c.mu.Lock()
	d := details
	c.logOnDetails = &d
	c.machineID = createMachineID(details.AccountName)
	c.loggingOff = false
	c.relogging = false
	c.mu.Unlock()

	go c.connect()
}

// LogOff disconnects cleanly and disables automatic reconnection.
func (c *Client) LogOff() {
	c.mu.Lock()
	c.loggingOff = true
	c.clearTimersLocked()
	ws := c.ws
	loggedIn := c.steamID != ""
	c.mu.Unlock()

	if ws != nil && loggedIn {
		_ = c.sendProto(eMsgClientLogOff, getSteamProtos().clientLogOff, map[string]any{}, nil, nil)
	}

	c.mu.Lock()
	c.closeSocketLocked()
	c.steamID = ""
	c.sessionID = 0
	c.mu.Unlock()
}

// Relog disconnects and reconnects after 1 second.
func (c *Client) Relog() {
	c.mu.Lock()
	if c.logOnDetails == nil {
		c.mu.Unlock()
		return
	}
	c.relogging = true
	c.clearTimersLocked()
	ws := c.ws
	loggedIn := c.steamID != ""
	c.mu.Unlock()

	if ws != nil && loggedIn {
		_ = c.sendProto(eMsgClientLogOff, getSteamProtos().clientLogOff, map[string]any{}, nil, nil)
	}

	c.mu.Lock()
	c.closeSocketLocked()
	c.steamID = ""
	c.sessionID = 0
	c.reconnectTimer = time.AfterFunc(1*time.Second, func() {
		c.mu.Lock()
		c.relogging = false
		c.reconnectTimer = nil
		c.mu.Unlock()
		go c.connect()
	})
	c.mu.Unlock()
}

// GamesPlayed notifies Steam that the account is playing the given AppIDs.
func (c *Client) GamesPlayed(appIDs ...uint32) {
	games := make([]map[string]any, len(appIDs))
	for i, id := range appIDs {
		games[i] = map[string]any{"game_id": id}
	}
	_ = c.sendProto(eMsgClientGamesPlayedWithDataBlob, getSteamProtos().clientGamesPlayed, map[string]any{
		"games_played": games,
	}, nil, nil)
	if c.cb.OnAppLaunched != nil {
		for _, id := range appIDs {
			c.cb.OnAppLaunched(id)
		}
	}
}

// SendToGC sends a protobuf message to the specified Game Coordinator.
func (c *Client) SendToGC(appid uint32, msgType uint32, protoBufHeader map[string]any, payload []byte, cb GCJobHandler) {
	c.mu.Lock()
	if c.ws == nil || c.steamID == "" {
		c.mu.Unlock()
		return
	}
	sourceJobID := jobIDNone
	if cb != nil {
		c.gcJobSeq++
		sourceJobID = strconv.FormatUint(c.gcJobSeq, 10)
		c.gcJobs[sourceJobID] = cb
		time.AfterFunc(15*time.Second, func() {
			c.mu.Lock()
			delete(c.gcJobs, sourceJobID)
			c.mu.Unlock()
		})
	}
	c.mu.Unlock()

	p := getSteamProtos()
	maskedMsgType := msgType | protoMask
	hdrMap := make(map[string]any, len(protoBufHeader)+1)
	for k, v := range protoBufHeader {
		hdrMap[k] = v
	}
	hdrMap["jobid_source"] = sourceJobID

	innerHdr, err := p.header.Encode(hdrMap)
	if err != nil {
		return
	}

	gcPayload := make([]byte, 8+len(innerHdr)+len(payload))
	binary.LittleEndian.PutUint32(gcPayload[0:4], maskedMsgType)
	binary.LittleEndian.PutUint32(gcPayload[4:8], uint32(len(innerHdr)))
	copy(gcPayload[8:], innerHdr)
	copy(gcPayload[8+len(innerHdr):], payload)

	_ = c.sendProto(
		eMsgClientToGC,
		p.gcClient,
		map[string]any{
			"appid":   appid,
			"msgtype": maskedMsgType,
			"payload": gcPayload,
		},
		map[string]any{"routing_appid": appid},
		nil,
	)
}

// GetAliases queries persona name history for the given SteamID64 list.
func (c *Client) GetAliases(ctx context.Context, userSteamIDs []string) (map[string][]AliasEntry, error) {
	filtered := make([]map[string]any, 0, len(userSteamIDs))
	for _, id := range userSteamIDs {
		if id != "" {
			filtered = append(filtered, map[string]any{"steamid": id})
		}
	}

	c.mu.Lock()
	connected := c.ws != nil && c.steamID != ""
	c.mu.Unlock()
	if !connected {
		return nil, errors.New("Not connected to Steam")
	}

	type result struct {
		aliases map[string][]AliasEntry
		err     error
	}
	ch := make(chan result, 1)

	p := getSteamProtos()
	err := c.sendProto(
		eMsgClientAMGetPersonaNameHistory,
		p.getPersonaNameHistory,
		map[string]any{
			"id_count": len(filtered),
			"Ids":      filtered,
		},
		nil,
		func(bodyBuf []byte, _ *proto.Message) {
			decoded, err := p.getPersonaNameHistoryResponse.Decode(bodyBuf)
			if err != nil {
				ch <- result{err: err}
				return
			}
			out := make(map[string][]AliasEntry)
			for _, item := range decoded.GetRepeated("responses") {
				resp, ok := item.(*proto.Message)
				if !ok {
					continue
				}
				er, _ := resp.GetInt32("eresult")
				if EResult(er) != EResultOK {
					ch <- result{err: newEResultError(EResult(er), "")}
					return
				}
				steamID := resp.GetString("steamid")
				rawNames := resp.GetRepeated("names")
				entries := make([]AliasEntry, 0, len(rawNames))
				for _, nItem := range rawNames {
					nm, ok := nItem.(*proto.Message)
					if !ok {
						continue
					}
					ts, _ := nm.GetUint32("name_since")
					entries = append(entries, AliasEntry{
						Name:      nm.GetString("name"),
						NameSince: time.Unix(int64(ts), 0).UTC().Format("2006-01-02T15:04:05.000Z"),
					})
				}
				out[steamID] = entries
			}
			ch <- result{aliases: out}
		},
	)
	if err != nil {
		return nil, err
	}

	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()

	select {
	case res := <-ch:
		return res.aliases, res.err
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-timer.C:
		return nil, errors.New("Request timed out")
	}
}

func (c *Client) connect() {
	c.mu.Lock()
	if c.loggingOff || c.logOnDetails == nil {
		c.mu.Unlock()
		return
	}
	c.clearTimersLocked()
	c.closeSocketLocked()
	c.mu.Unlock()

	servers, err := getWebSocketCMServers()
	if err != nil || len(servers) == 0 {
		c.scheduleReconnect()
		return
	}
	topN := len(servers)
	if topN > 5 {
		topN = 5
	}
	endpoint := servers[rand.IntN(topN)].Endpoint

	dialer := websocket.Dialer{
		HandshakeTimeout: 10 * time.Second,
	}
	ws, _, err := dialer.Dial("wss://"+endpoint+"/cmsocket/", nil)
	if err != nil {
		c.scheduleReconnect()
		return
	}

	c.mu.Lock()
	if c.loggingOff {
		c.mu.Unlock()
		_ = ws.Close()
		return
	}
	c.ws = ws
	c.mu.Unlock()

	go c.readLoop(ws)
	go c.onOpen(ws)
}

func (c *Client) readLoop(ws *websocket.Conn) {
	for {
		msgType, data, err := ws.ReadMessage()
		if err != nil {
			break
		}
		if msgType == websocket.BinaryMessage {
			c.handlePacket(data)
		}
	}

	c.mu.Lock()
	if c.ws != ws {
		c.mu.Unlock()
		return
	}
	c.ws = nil
	c.clearTimersLocked()
	c.jobs = make(map[string]jobHandler)
	c.gcJobs = make(map[string]GCJobHandler)
	wasLoggedOn := c.steamID != ""
	c.steamID = ""
	c.sessionID = 0
	loggingOff := c.loggingOff
	relogging := c.relogging
	c.mu.Unlock()

	if !loggingOff && !relogging {
		if wasLoggedOn && c.cb.OnDisconnected != nil {
			c.cb.OnDisconnected(EResultNoConnection, "WebSocket closed")
		}
		c.scheduleReconnect()
	}
}

func (c *Client) onOpen(ws *websocket.Conn) {
	c.mu.Lock()
	details := c.logOnDetails
	refreshToken := c.refreshToken
	tempSteamID := c.tempSteamID
	machineID := c.machineID
	c.mu.Unlock()

	if details == nil {
		return
	}

	p := getSteamProtos()
	if err := c.sendProto(eMsgClientHello, p.clientHello, map[string]any{
		"protocol_version": protocolVersion,
	}, nil, nil); err != nil {
		c.closeAndReconnect(ws)
		return
	}

	if refreshToken == "" || tempSteamID == "" {
		authed, err := c.authenticate(*details, machineID)
		if err != nil {
			c.mu.Lock()
			c.closeSocketLocked()
			c.mu.Unlock()
			eresult := EResultServiceUnavailable
			var steamErr *Error
			if errors.As(err, &steamErr) {
				eresult = steamErr.EResult
			}
			if eresult == EResultFail || eresult == EResultServiceUnavailable || eresult == EResultTryAnotherCM {
				c.scheduleReconnect()
			} else if c.cb.OnError != nil {
				c.cb.OnError(newEResultError(eresult, err.Error()))
			}
			return
		}
		if !authed {
			return
		}
		c.mu.Lock()
		if c.ws != ws {
			c.mu.Unlock()
			return
		}
		refreshToken = c.refreshToken
		c.mu.Unlock()
	}

	c.mu.Lock()
	if c.ws != ws {
		c.mu.Unlock()
		return
	}
	c.logonTimer = time.AfterFunc(10*time.Second, func() {
		c.mu.Lock()
		stillWaiting := c.ws == ws && c.steamID == ""
		if stillWaiting {
			c.closeSocketLocked()
		}
		c.mu.Unlock()
		if stillWaiting {
			c.scheduleReconnect()
		}
	})
	c.mu.Unlock()

	_ = c.sendProto(eMsgClientLogon, p.clientLogon, map[string]any{
		"protocol_version":             protocolVersion,
		"client_os_type":               clientOSTypeW11,
		"client_language":              "english",
		"should_remember_password":     true,
		"supports_rate_limit_response": true,
		"machine_name":                 "",
		"machine_id":                   machineID,
		"obfuscated_private_ip":        map[string]any{"v4": uint32(0)},
		"chat_mode":                    uint32(2),
		"access_token":                 refreshToken,
	}, nil, nil)
}

func (c *Client) closeAndReconnect(ws *websocket.Conn) {
	c.mu.Lock()
	if c.ws == ws {
		c.closeSocketLocked()
	}
	c.mu.Unlock()
	c.scheduleReconnect()
}

func (c *Client) authenticate(details LogOnDetails, machineID []byte) (bool, error) {
	p := getSteamProtos()

	rsaResp, err := c.callNonAuthedService(
		"Authentication.GetPasswordRSAPublicKey#1",
		p.getRsaKeyReq,
		map[string]any{"account_name": details.AccountName},
		p.getRsaKeyResp,
	)
	if err != nil {
		return false, err
	}

	encryptedPassword, err := rsaEncryptPassword(
		details.Password,
		rsaResp.GetString("publickey_mod"),
		rsaResp.GetString("publickey_exp"),
	)
	if err != nil {
		return false, err
	}

	hostname, _ := os.Hostname()
	beginResp, err := c.callNonAuthedService(
		"Authentication.BeginAuthSessionViaCredentials#1",
		p.beginAuthReq,
		map[string]any{
			"account_name":         details.AccountName,
			"encrypted_password":   encryptedPassword,
			"encryption_timestamp": rsaResp.GetString("timestamp"),
			"remember_login":       true,
			"persistence":          int32(1),
			"website_id":           "Client",
			"device_details": map[string]any{
				"device_friendly_name": hostname,
				"platform_type":        int32(1),
				"os_type":              int32(clientOSTypeW11),
				"machine_id":           machineID,
			},
		},
		p.beginAuthResp,
	)
	if err != nil {
		return false, err
	}

	rawConfs := beginResp.GetRepeated("allowed_confirmations")
	hasNoneConf := false
	emailDomain := ""
	for _, item := range rawConfs {
		conf, ok := item.(*proto.Message)
		if !ok {
			continue
		}
		ct, _ := conf.GetInt32("confirmation_type")
		if ct == 1 {
			hasNoneConf = true
		} else if ct == 2 && emailDomain == "" {
			emailDomain = conf.GetString("associated_message")
		}
	}
	if len(rawConfs) > 0 && !hasNoneConf {
		c.mu.Lock()
		c.loggingOff = true
		c.closeSocketLocked()
		c.mu.Unlock()
		if c.cb.OnSteamGuard != nil {
			c.cb.OnSteamGuard(emailDomain)
		}
		return false, nil
	}

	intervalSec := beginResp.GetFloat32("interval")
	if intervalSec <= 0 {
		intervalSec = 1
	}
	pollInterval := time.Duration(intervalSec * float32(time.Second))
	if pollInterval < 500*time.Millisecond {
		pollInterval = 500 * time.Millisecond
	}

	clientID := beginResp.GetString("client_id")
	requestID := beginResp.GetBytes("request_id")
	deadline := time.Now().Add(15 * time.Second)

	for time.Now().Before(deadline) {
		pollResp, err := c.callNonAuthedService(
			"Authentication.PollAuthSessionStatus#1",
			p.pollAuthReq,
			map[string]any{
				"client_id":  clientID,
				"request_id": requestID,
			},
			p.pollAuthResp,
		)
		if err != nil {
			return false, err
		}
		if newCID := pollResp.GetString("new_client_id"); newCID != "" && newCID != "0" {
			clientID = newCID
		}
		if rt := pollResp.GetString("refresh_token"); rt != "" {
			c.mu.Lock()
			c.refreshToken = rt
			c.tempSteamID = beginResp.GetString("steamid")
			c.mu.Unlock()
			return true, nil
		}
		time.Sleep(pollInterval)
	}

	return false, newEResultError(EResultTimeout, "Timed out waiting for Steam auth session")
}

func (c *Client) callNonAuthedService(
	targetJobName string,
	reqType *proto.Type,
	reqData map[string]any,
	respType *proto.Type,
) (*proto.Message, error) {
	type result struct {
		msg *proto.Message
		err error
	}
	ch := make(chan result, 1)

	err := c.sendProto(
		eMsgServiceMethodCallFromClientNonAuthed,
		reqType,
		reqData,
		map[string]any{
			"target_job_name": targetJobName,
			"realm":           uint32(1),
		},
		func(bodyBuf []byte, hdr *proto.Message) {
			er, ok := hdr.GetInt32("eresult")
			if !ok {
				er = int32(EResultOK)
			}
			if EResult(er) != EResultOK {
				ch <- result{err: newEResultError(EResult(er), hdr.GetString("error_message"))}
				return
			}
			decoded, err := respType.Decode(bodyBuf)
			ch <- result{msg: decoded, err: err}
		},
	)
	if err != nil {
		return nil, err
	}

	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()

	select {
	case res := <-ch:
		return res.msg, res.err
	case <-timer.C:
		return nil, newEResultError(EResultTimeout, targetJobName+" timed out")
	}
}

func (c *Client) sendProto(
	emsg uint32,
	protoType *proto.Type,
	data map[string]any,
	extraHeader map[string]any,
	cb jobHandler,
) error {
	c.mu.Lock()
	ws := c.ws
	if ws == nil {
		c.mu.Unlock()
		return errors.New("websocket not connected")
	}

	jobidSource := jobIDNone
	if cb != nil {
		c.jobSeq++
		jobidSource = strconv.FormatUint(c.jobSeq, 10)
		c.jobs[jobidSource] = cb
	}

	isNonAuthed := emsg == eMsgClientHello || emsg == eMsgServiceMethodCallFromClientNonAuthed
	sessionID := int32(0)
	steamID := "0"
	if !isNonAuthed {
		sessionID = c.sessionID
		if c.steamID != "" {
			steamID = c.steamID
		} else if c.tempSteamID != "" {
			steamID = c.tempSteamID
		}
	}
	c.mu.Unlock()

	hdrMap := make(map[string]any, len(extraHeader)+4)
	for k, v := range extraHeader {
		hdrMap[k] = v
	}
	hdrMap["client_sessionid"] = sessionID
	hdrMap["steamid"] = steamID
	hdrMap["jobid_source"] = jobidSource
	hdrMap["jobid_target"] = jobIDNone

	hdrBytes, err := getSteamProtos().header.Encode(hdrMap)
	if err != nil {
		return err
	}
	bodyBytes, err := protoType.Encode(data)
	if err != nil {
		return err
	}

	frame := make([]byte, 8+len(hdrBytes)+len(bodyBytes))
	binary.LittleEndian.PutUint32(frame[0:4], emsg|protoMask)
	binary.LittleEndian.PutUint32(frame[4:8], uint32(len(hdrBytes)))
	copy(frame[8:], hdrBytes)
	copy(frame[8+len(hdrBytes):], bodyBytes)

	c.writeMu.Lock()
	err = ws.WriteMessage(websocket.BinaryMessage, frame)
	c.writeMu.Unlock()
	return err
}

func (c *Client) handlePacket(buf []byte) {
	if len(buf) < 8 {
		return
	}
	rawEMsg := binary.LittleEndian.Uint32(buf[0:4])
	emsg := rawEMsg &^ protoMask
	isProto := (rawEMsg & protoMask) != 0
	if !isProto {
		return
	}

	hdrLen := binary.LittleEndian.Uint32(buf[4:8])
	if uint64(len(buf)) < 8+uint64(hdrLen) {
		return
	}

	p := getSteamProtos()
	header, err := p.header.Decode(buf[8 : 8+hdrLen])
	if err != nil {
		return
	}
	bodyBuf := buf[8+hdrLen:]

	if sessID, ok := header.GetInt32("client_sessionid"); ok && sessID != 0 {
		if sid := header.GetString("steamid"); sid != "" && sid != "0" {
			c.mu.Lock()
			c.sessionID = sessID
			c.steamID = sid
			c.mu.Unlock()
		}
	}

	if emsg == eMsgMulti {
		multi, err := p.multi.Decode(bodyBuf)
		if err != nil {
			return
		}
		payload := multi.GetBytes("message_body")
		if sizeUnzipped, ok := multi.GetUint32("size_unzipped"); ok && sizeUnzipped > 0 {
			gz, err := gzip.NewReader(bytes.NewReader(payload))
			if err != nil {
				return
			}
			unzipped, err := io.ReadAll(gz)
			_ = gz.Close()
			if err != nil {
				return
			}
			payload = unzipped
		}
		offset := 0
		for offset+4 <= len(payload) {
			subSize := int(binary.LittleEndian.Uint32(payload[offset : offset+4]))
			offset += 4
			if subSize < 0 || offset+subSize > len(payload) {
				break
			}
			c.handlePacket(payload[offset : offset+subSize])
			offset += subSize
		}
		return
	}

	targetJobID := header.GetString("jobid_target")
	if targetJobID != "" && targetJobID != jobIDNone {
		c.mu.Lock()
		cb, ok := c.jobs[targetJobID]
		if ok {
			delete(c.jobs, targetJobID)
		}
		c.mu.Unlock()
		if ok {
			cb(bodyBuf, header)
			return
		}
	}

	switch emsg {
	case eMsgClientLogOnResponse:
		if resp, err := p.clientLogonResponse.Decode(bodyBuf); err == nil {
			c.handleLogOnResponse(resp)
		}
	case eMsgClientLoggedOff:
		er := EResultFail
		if resp, err := p.clientLoggedOff.Decode(bodyBuf); err == nil {
			if code, ok := resp.GetInt32("eresult"); ok {
				er = EResult(code)
			}
		}
		c.handleLoggedOff(er)
	case eMsgClientFromGC:
		if gc, err := p.gcClient.Decode(bodyBuf); err == nil {
			c.handleFromGC(gc)
		}
	}
}

func (c *Client) handleLogOnResponse(body *proto.Message) {
	c.mu.Lock()
	if c.logonTimer != nil {
		c.logonTimer.Stop()
		c.logonTimer = nil
	}
	c.mu.Unlock()

	code, ok := body.GetInt32("eresult")
	if !ok {
		code = int32(EResultFail)
	}
	eresult := EResult(code)

	switch eresult {
	case EResultOK:
		c.mu.Lock()
		if c.steamID == "" {
			if sid := body.GetString("client_supplied_steamid"); sid != "" {
				c.steamID = sid
			}
		}
		if pubIP := body.GetMessage("public_ip"); pubIP != nil {
			if v4, ok := pubIP.GetUint32("v4"); ok && v4 != 0 {
				c.publicIP = intToIPv4(v4)
			}
		}
		hbSec, _ := body.GetInt32("heartbeat_seconds")
		if hbSec <= 0 {
			hbSec, _ = body.GetInt32("legacy_out_of_game_heartbeat_seconds")
		}
		if hbSec <= 0 {
			hbSec = 30
		}
		stopCh := make(chan struct{})
		c.heartbeatStop = stopCh
		c.mu.Unlock()

		go func(interval time.Duration, stop <-chan struct{}) {
			ticker := time.NewTicker(interval)
			defer ticker.Stop()
			for {
				select {
				case <-ticker.C:
					_ = c.sendProto(eMsgClientHeartBeat, getSteamProtos().clientHeartBeat, map[string]any{}, nil, nil)
				case <-stop:
					return
				}
			}
		}(time.Duration(hbSec)*time.Second, stopCh)

		if c.cb.OnLoggedOn != nil {
			c.cb.OnLoggedOn()
		}

	case EResultAccountLogonDenied, EResultAccountLoginDeniedNeedTwoFactor:
		c.mu.Lock()
		c.loggingOff = true
		c.closeSocketLocked()
		c.mu.Unlock()
		domain := ""
		if eresult == EResultAccountLogonDenied {
			domain = body.GetString("email_domain")
		}
		if c.cb.OnSteamGuard != nil {
			c.cb.OnSteamGuard(domain)
		}

	case EResultFail, EResultServiceUnavailable, EResultTryAnotherCM:
		c.mu.Lock()
		c.closeSocketLocked()
		c.mu.Unlock()
		c.scheduleReconnect()

	default:
		c.mu.Lock()
		c.loggingOff = true
		c.closeSocketLocked()
		c.mu.Unlock()
		if c.cb.OnError != nil {
			c.cb.OnError(newEResultError(eresult, ""))
		}
	}
}

func (c *Client) handleLoggedOff(eresult EResult) {
	c.mu.Lock()
	c.clearTimersLocked()
	wasLoggedOn := c.steamID != ""
	c.steamID = ""
	c.sessionID = 0
	c.closeSocketLocked()
	c.mu.Unlock()

	if eresult == EResultFail || eresult == EResultNoConnection || eresult == EResultServiceUnavailable || eresult == EResultTryAnotherCM {
		if wasLoggedOn && c.cb.OnDisconnected != nil {
			c.cb.OnDisconnected(eresult, eresult.String())
		}
		c.scheduleReconnect()
	} else {
		c.mu.Lock()
		c.loggingOff = true
		c.mu.Unlock()
		if c.cb.OnError != nil {
			c.cb.OnError(newEResultError(eresult, ""))
		}
	}
}

func (c *Client) handleFromGC(body *proto.Message) {
	rawMsgType, _ := body.GetUint32("msgtype")
	msgType := rawMsgType &^ protoMask
	rawPayload := body.GetBytes("payload")
	if len(rawPayload) < 8 {
		return
	}

	targetJobID := jobIDNone
	var payload []byte
	if (rawMsgType & protoMask) != 0 {
		hdrLen := int(int32(binary.LittleEndian.Uint32(rawPayload[4:8])))
		if hdrLen < 0 || len(rawPayload) < 8+hdrLen {
			return
		}
		protoHdr, err := getSteamProtos().header.Decode(rawPayload[8 : 8+hdrLen])
		if err != nil {
			return
		}
		if tid := protoHdr.GetString("jobid_target"); tid != "" {
			targetJobID = tid
		}
		payload = rawPayload[8+hdrLen:]
	} else {
		if len(rawPayload) < 18 {
			return
		}
		payload = rawPayload[18:]
	}

	appid, _ := body.GetUint32("appid")
	if targetJobID != jobIDNone {
		c.mu.Lock()
		cb, ok := c.gcJobs[targetJobID]
		if ok {
			delete(c.gcJobs, targetJobID)
		}
		c.mu.Unlock()
		if ok {
			cb(appid, msgType, payload)
			return
		}
	}

	if c.cb.OnReceivedFromGC != nil {
		c.cb.OnReceivedFromGC(appid, msgType, payload)
	}
}

func (c *Client) scheduleReconnect() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.loggingOff || c.reconnectTimer != nil {
		return
	}
	c.reconnectTimer = time.AfterFunc(2*time.Second, func() {
		c.mu.Lock()
		c.reconnectTimer = nil
		c.mu.Unlock()
		go c.connect()
	})
}

func (c *Client) clearTimersLocked() {
	if c.heartbeatStop != nil {
		close(c.heartbeatStop)
		c.heartbeatStop = nil
	}
	if c.logonTimer != nil {
		c.logonTimer.Stop()
		c.logonTimer = nil
	}
	if c.reconnectTimer != nil {
		c.reconnectTimer.Stop()
		c.reconnectTimer = nil
	}
}

func (c *Client) closeSocketLocked() {
	if c.ws != nil {
		ws := c.ws
		c.ws = nil
		_ = ws.Close()
	}
}
