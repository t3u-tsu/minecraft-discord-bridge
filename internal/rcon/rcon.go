// Package rcon implements the Source RCON client protocol used to control
// Minecraft servers over TCP or Unix domain sockets.
package rcon

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"strings"
	"sync/atomic"
	"time"
)

const (
	packetCommand = 2
	packetAuth    = 3
)

// Per the Source RCON protocol a single response packet carries at most
// ~4096 bytes; larger replies (e.g. a long "whitelist list") arrive
// fragmented, so Execute assembles multiple packets.
const maxPacketSize = 4096
const maxResponseBytes = 64 * 1024

// Servers answer every command packet exactly once, so a trailing probe
// command marks the end of the real response stream. Its "Unknown command"
// reply is the price of reliable end-of-response detection.
const endOfResponseProbe = "mcbridge-end-of-response"

// readTimeout bounds each auth/execute exchange; a variable so tests can
// shorten it.
var readTimeout = 30 * time.Second

type Client struct {
	conn   net.Conn
	nextID atomic.Int32
}

// Dial connects to network/address ("tcp", "127.0.0.1:25575" or "unix",
// "/run/minecraft/my-server.rcon") and authenticates with password.
func Dial(network, address, password string) (*Client, error) {
	conn, err := net.DialTimeout(network, address, 5*time.Second)
	if err != nil {
		return nil, err
	}

	client := &Client{conn: conn}

	if err := client.authenticate(password); err != nil {
		log.Printf("[rcon] authentication failed for %s: %v", address, err)
		conn.Close()
		return nil, err
	}

	return client, nil
}

func (c *Client) authenticate(password string) error {
	reqID := c.nextID.Add(1)
	if err := c.writePacket(reqID, packetAuth, password); err != nil {
		return fmt.Errorf("auth: %w", err)
	}
	if err := c.conn.SetReadDeadline(time.Now().Add(readTimeout)); err != nil {
		return fmt.Errorf("auth: %w", err)
	}

	// Source RCON signals a wrong password with response ID -1
	// instead of echoing the request ID.
	resID, _, err := c.readPacket()
	if err != nil {
		return fmt.Errorf("auth: %w", err)
	}
	if resID == -1 {
		return errors.New("authentication failed (invalid password)")
	}
	if resID != reqID {
		return fmt.Errorf("auth: unexpected response id %d (want %d)", resID, reqID)
	}

	return nil
}

// Execute runs one command and returns the assembled response.
func (c *Client) Execute(command string) (string, error) {
	cmdID := c.nextID.Add(1)
	if err := c.writePacket(cmdID, packetCommand, command); err != nil {
		return "", fmt.Errorf("execute: %w", err)
	}

	probeID := c.nextID.Add(1)
	if err := c.writePacket(probeID, packetCommand, endOfResponseProbe); err != nil {
		return "", fmt.Errorf("execute: %w", err)
	}

	if err := c.conn.SetReadDeadline(time.Now().Add(readTimeout)); err != nil {
		return "", fmt.Errorf("execute: %w", err)
	}

	var response strings.Builder
	for {
		id, payload, err := c.readPacket()
		if err != nil {
			// A server that swallows the probe never answers it; keep the
			// payload already collected instead of failing the command.
			if errors.Is(err, os.ErrDeadlineExceeded) && response.Len() > 0 {
				log.Printf("[rcon] end-of-response probe unanswered, returning partial reply")
				return response.String(), nil
			}
			return "", fmt.Errorf("execute: %w", err)
		}

		switch id {
		case probeID:
			return response.String(), nil
		case cmdID:
			if response.Len()+len(payload) > maxResponseBytes {
				return "", errors.New("execute: response exceeds size limit")
			}
			response.WriteString(payload)
		}
	}
}

func (c *Client) Close() error {
	return c.conn.Close()
}

func (c *Client) writePacket(id, packetType int32, payload string) error {
	payloadBytes := []byte(payload)
	if len(payloadBytes) > 1446 {
		return errors.New("payload exceeds maximum packet size")
	}
	if bytes.IndexByte(payloadBytes, 0) != -1 {
		return errors.New("payload contains NUL byte")
	}
	if err := c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second)); err != nil {
		return err
	}

	var buf bytes.Buffer
	for _, v := range []int32{int32(len(payloadBytes) + 10), id, packetType} {
		if err := binary.Write(&buf, binary.LittleEndian, v); err != nil {
			return err
		}
	}
	buf.Write(payloadBytes)
	buf.WriteByte(0) // null-terminated payload
	buf.WriteByte(0) // empty string terminates the packet

	_, err := c.conn.Write(buf.Bytes())
	return err
}

// readPacket reads one full RCON packet; the read deadline set by the caller
// bounds the whole exchange.
func (c *Client) readPacket() (int32, string, error) {
	sizeBuf := make([]byte, 4)
	if _, err := io.ReadFull(c.conn, sizeBuf); err != nil {
		return 0, "", fmt.Errorf("reading size: %w", err)
	}

	var size int32
	if err := binary.Read(bytes.NewReader(sizeBuf), binary.LittleEndian, &size); err != nil {
		return 0, "", err
	}
	if size < 10 || size > maxPacketSize {
		return 0, "", fmt.Errorf("invalid response size: %d", size)
	}

	body := make([]byte, size)
	if _, err := io.ReadFull(c.conn, body); err != nil {
		return 0, "", fmt.Errorf("reading packet body: %w", err)
	}

	var id int32
	if err := binary.Read(bytes.NewReader(body[:4]), binary.LittleEndian, &id); err != nil {
		return 0, "", fmt.Errorf("reading response id: %w", err)
	}
	// body[4:8] is the packet type; servers fill it inconsistently, so it is
	// not validated.

	data := body[8:]
	if nullIdx := bytes.IndexByte(data, 0); nullIdx != -1 {
		data = data[:nullIdx]
	}

	return id, string(data), nil
}
