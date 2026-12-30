package rcon

import (
	"bytes"
	"encoding/binary"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

// fakeServer answers auth and every command via handle; responses longer
// than one packet are fragmented like a real server would. If answerProbe is
// false the server never answers the end-of-response probe, like a wrapper
// that swallows unknown commands.
func fakeServer(t *testing.T, answerProbe bool, handle func(cmd string) string) (addr string) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })

	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				for {
					packetType, id, payload, err := readPacket(conn)
					if err != nil {
						return
					}
					switch packetType {
					case packetAuth:
						writePacket(conn, id, packetAuth, "")
					case packetCommand:
						if payload == endOfResponseProbe && !answerProbe {
							continue
						}
						writeResponseFragments(conn, id, handle(payload))
					}
				}
			}()
		}
	}()

	return l.Addr().String()
}

func TestDialAuthSucceeds(t *testing.T) {
	addr := fakeServer(t, true, func(string) string { return "" })
	client, err := Dial("tcp", addr, "pw")
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	defer client.Close()
}

func TestDialAuthWrongPassword(t *testing.T) {
	// A server that rejects auth answers with ID -1.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		conn, err := l.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _, _, err = readPacket(conn)
		if err != nil {
			return
		}
		writePacket(conn, -1, packetAuth, "")
	}()

	if _, err := Dial("tcp", l.Addr().String(), "wrong"); err == nil || !strings.Contains(err.Error(), "invalid password") {
		t.Fatalf("auth error = %v", err)
	}
}

func TestExecuteAssemblesFragmentedResponse(t *testing.T) {
	long := strings.Repeat("player", 1000) // ~6KB, spans two packets
	addr := fakeServer(t, true, func(cmd string) string {
		if cmd == "whitelist list" {
			return long
		}
		return ""
	})

	client, err := Dial("tcp", addr, "pw")
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	defer client.Close()

	res, err := client.Execute("whitelist list")
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if res != long {
		t.Errorf("fragmented response reassembled wrongly: got %d bytes, want %d", len(res), len(long))
	}
}

func TestExecuteProbeTimeoutReturnsPartialResponse(t *testing.T) {
	oldTimeout := readTimeout
	readTimeout = 300 * time.Millisecond
	t.Cleanup(func() { readTimeout = oldTimeout })

	addr := fakeServer(t, false, func(cmd string) string {
		if cmd == "whitelist list" {
			return "There are 2 whitelisted players"
		}
		return ""
	})

	client, err := Dial("tcp", addr, "pw")
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	defer client.Close()

	res, err := client.Execute("whitelist list")
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if res != "There are 2 whitelisted players" {
		t.Errorf("partial response = %q", res)
	}
}

func TestExecuteConnRefused(t *testing.T) {
	if _, err := Dial("tcp", "127.0.0.1:1", "pw"); err == nil {
		t.Fatal("expected dial failure")
	}
}

// Wire helpers for the fake server.

func readPacket(conn net.Conn) (packetType, id int32, payload string, err error) {
	sizeBuf := make([]byte, 4)
	if _, err = io.ReadFull(conn, sizeBuf); err != nil {
		return
	}
	var size int32
	if err = binary.Read(bytes.NewReader(sizeBuf), binary.LittleEndian, &size); err != nil {
		return
	}
	body := make([]byte, size)
	if _, err = io.ReadFull(conn, body); err != nil {
		return
	}
	if err = binary.Read(bytes.NewReader(body[:4]), binary.LittleEndian, &id); err != nil {
		return
	}
	packetType = int32(binary.LittleEndian.Uint32(body[4:8]))
	payload = string(body[8:])
	if nullIdx := strings.IndexByte(payload, 0); nullIdx != -1 {
		payload = payload[:nullIdx]
	}
	return
}

func writePacket(conn net.Conn, id, packetType int32, payload string) {
	payloadBytes := []byte(payload)
	buf := binary.LittleEndian.AppendUint32(nil, uint32(len(payloadBytes)+10))
	buf = binary.LittleEndian.AppendUint32(buf, uint32(id))
	buf = binary.LittleEndian.AppendUint32(buf, uint32(packetType))
	buf = append(buf, payloadBytes...)
	buf = append(buf, 0, 0)
	conn.Write(buf)
}

func writeResponseFragments(conn net.Conn, id int32, payload string) {
	for {
		chunk := payload
		if len(chunk) > 4080 {
			chunk = payload[:4080]
		}
		writePacket(conn, id, packetCommand, chunk)
		if len(chunk) == len(payload) {
			return
		}
		payload = payload[len(chunk):]
	}
}

func TestDialAuthRejectsMismatchedResponseID(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		conn, err := l.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_, reqID, _, err := readPacket(conn)
		if err != nil {
			return
		}
		writePacket(conn, reqID+5, packetAuth, "")
	}()

	if _, err := Dial("tcp", l.Addr().String(), "pw"); err == nil || !strings.Contains(err.Error(), "unexpected response id") {
		t.Fatalf("auth error = %v", err)
	}
}

func TestWritePacketRejectsNULAndOversizedPayloads(t *testing.T) {
	c := &Client{}
	if err := c.writePacket(1, packetCommand, "bad\x00command"); err == nil || !strings.Contains(err.Error(), "NUL") {
		t.Errorf("NUL payload err = %v", err)
	}
	if err := c.writePacket(1, packetCommand, strings.Repeat("a", 1447)); err == nil || !strings.Contains(err.Error(), "maximum packet size") {
		t.Errorf("oversized payload err = %v", err)
	}
}

func TestExecuteAcceptsMaximumPayload(t *testing.T) {
	addr := fakeServer(t, true, func(string) string { return "ok" })
	client, err := Dial("tcp", addr, "pw")
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	defer client.Close()
	if _, err := client.Execute(strings.Repeat("a", 1446)); err != nil {
		t.Fatalf("max payload Execute: %v", err)
	}
}
