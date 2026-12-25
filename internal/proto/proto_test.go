package proto

import (
	"encoding/json"
	"testing"

	protoembed "github.com/odota/retriever-go/proto"
)

func TestRetrieverProtoRoundTripAndJSON(t *testing.T) {
	root, err := FromJSONBytes(protoembed.RetrieverJSON)
	if err != nil {
		t.Fatalf("FromJSONBytes failed: %v", err)
	}

	matchRespType, err := root.LookupType("CMsgGCMatchDetailsResponse")
	if err != nil {
		t.Fatalf("LookupType failed: %v", err)
	}

	wire, err := matchRespType.Encode(map[string]any{
		"result": uint32(1),
		"match": map[string]any{
			"match_id":    uint64(1350707231),
			"duration":    uint32(2220),
			"game_mode":   int32(22), // DOTA_GAMEMODE_ALL_DRAFT
			"replay_salt": uint32(461013615),
			"players": []map[string]any{
				{
					"account_id":  uint32(120269134),
					"hero_id":     uint32(100),
					"party_id":    uint64(0),
					"player_name": "Cherno Billy",
					"team_number": "DOTA_GC_TEAM_GOOD_GUYS",
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("Encode failed: %v", err)
	}

	decoded, err := matchRespType.Decode(wire)
	if err != nil {
		t.Fatalf("Decode failed: %v", err)
	}

	if res, ok := decoded.GetUint32("result"); !ok || res != 1 {
		t.Fatalf("expected result=1, got %v (ok=%v)", res, ok)
	}
	matchMsg := decoded.GetMessage("match")
	if matchMsg == nil {
		t.Fatalf("expected match submessage")
	}
	if gm, ok := matchMsg.GetInt32("game_mode"); !ok || gm != 22 {
		t.Fatalf("expected raw enum game_mode=22, got %v (ok=%v)", gm, ok)
	}

	jsonBytes, err := json.Marshal(decoded)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}

	var parsed map[string]any
	if err := json.Unmarshal(jsonBytes, &parsed); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}

	matchJSON := parsed["match"].(map[string]any)
	if matchJSON["match_id"] != "1350707231" {
		t.Fatalf("expected 64-bit match_id as string, got %#v", matchJSON["match_id"])
	}
	if matchJSON["game_mode"] != "DOTA_GAMEMODE_ALL_DRAFT" {
		t.Fatalf("expected enum name DOTA_GAMEMODE_ALL_DRAFT, got %#v", matchJSON["game_mode"])
	}
	players := matchJSON["players"].([]any)
	p0 := players[0].(map[string]any)
	if p0["party_id"] != "0" {
		t.Fatalf("expected party_id='0', got %#v", p0["party_id"])
	}
	if p0["team_number"] != "DOTA_GC_TEAM_GOOD_GUYS" {
		t.Fatalf("expected team_number=DOTA_GC_TEAM_GOOD_GUYS, got %#v", p0["team_number"])
	}
}
