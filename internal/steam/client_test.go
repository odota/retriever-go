package steam

import (
	"bytes"
	"compress/gzip"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"testing"
)

func TestCreateMachineID(t *testing.T) {
	id := createMachineID("testuser")
	if len(id) != 155 {
		t.Fatalf("expected machine ID length 155, got %d", len(id))
	}
	if id[0] != 0 || id[len(id)-2] != 8 || id[len(id)-1] != 8 {
		t.Fatalf("unexpected BinaryKV framing bytes")
	}
}

func TestRSAEncryptPassword(t *testing.T) {
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	modHex := hex.EncodeToString(priv.PublicKey.N.Bytes())
	expHex := fmt.Sprintf("%x", priv.PublicKey.E)

	ctB64, err := rsaEncryptPassword("s3cr3t!", modHex, expHex)
	if err != nil {
		t.Fatalf("rsaEncryptPassword: %v", err)
	}
	ct, err := base64.StdEncoding.DecodeString(ctB64)
	if err != nil {
		t.Fatalf("base64 decode: %v", err)
	}
	pt, err := rsa.DecryptPKCS1v15(rand.Reader, priv, ct)
	if err != nil {
		t.Fatalf("DecryptPKCS1v15: %v", err)
	}
	if string(pt) != "s3cr3t!" {
		t.Fatalf("expected 's3cr3t!', got %q", string(pt))
	}
}

func TestHandleMultiAndFromGC(t *testing.T) {
	gotAppID := uint32(0)
	gotMsgType := uint32(0)
	var gotPayload []byte

	c := NewClient(Callbacks{
		OnReceivedFromGC: func(appid uint32, msgType uint32, payload []byte) {
			gotAppID = appid
			gotMsgType = msgType
			gotPayload = append([]byte(nil), payload...)
		},
	})

	p := getSteamProtos()

	// Build inner GC payload: [msgtype|PROTO_MASK][hdrLen][innerHdr][payload]
	innerHdr, _ := p.header.Encode(map[string]any{"jobid_target": jobIDNone})
	wantBody := []byte("hello-gc")
	gcPayload := make([]byte, 8+len(innerHdr)+len(wantBody))
	binary.LittleEndian.PutUint32(gcPayload[0:4], 4004|protoMask)
	binary.LittleEndian.PutUint32(gcPayload[4:8], uint32(len(innerHdr)))
	copy(gcPayload[8:], innerHdr)
	copy(gcPayload[8+len(innerHdr):], wantBody)

	gcBody, _ := p.gcClient.Encode(map[string]any{
		"appid":   uint32(570),
		"msgtype": uint32(4004) | protoMask,
		"payload": gcPayload,
	})
	outerHdr, _ := p.header.Encode(map[string]any{"jobid_target": jobIDNone})
	subFrame := make([]byte, 8+len(outerHdr)+len(gcBody))
	binary.LittleEndian.PutUint32(subFrame[0:4], eMsgClientFromGC|protoMask)
	binary.LittleEndian.PutUint32(subFrame[4:8], uint32(len(outerHdr)))
	copy(subFrame[8:], outerHdr)
	copy(subFrame[8+len(outerHdr):], gcBody)

	// Wrap subFrame inside a gzipped CMsgMulti
	var multiRaw bytes.Buffer
	_ = binary.Write(&multiRaw, binary.LittleEndian, uint32(len(subFrame)))
	multiRaw.Write(subFrame)

	var gzBuf bytes.Buffer
	gz := gzip.NewWriter(&gzBuf)
	_, _ = gz.Write(multiRaw.Bytes())
	_ = gz.Close()

	multiBody, _ := p.multi.Encode(map[string]any{
		"size_unzipped": uint32(multiRaw.Len()),
		"message_body":  gzBuf.Bytes(),
	})
	multiFrame := make([]byte, 8+len(outerHdr)+len(multiBody))
	binary.LittleEndian.PutUint32(multiFrame[0:4], eMsgMulti|protoMask)
	binary.LittleEndian.PutUint32(multiFrame[4:8], uint32(len(outerHdr)))
	copy(multiFrame[8:], outerHdr)
	copy(multiFrame[8+len(outerHdr):], multiBody)

	c.handlePacket(multiFrame)

	if gotAppID != 570 || gotMsgType != 4004 || string(gotPayload) != "hello-gc" {
		t.Fatalf("unexpected GC dispatch: appid=%d msgType=%d payload=%q", gotAppID, gotMsgType, string(gotPayload))
	}
}
