package main

import (
	"bufio"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	wsText   = 0x1
	wsBinary = 0x2
	wsClose  = 0x8
	wsPing   = 0x9
	wsPong   = 0xA
	wsMaxMsg = 1 << 20
)

type WSConn struct {
	conn net.Conn
	br   *bufio.Reader
	wmu  sync.Mutex
	cmu  sync.Mutex
	dead bool
}

func wsAcceptKey(clientKey string) string {
	sum := sha1.Sum([]byte(clientKey + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	return base64.StdEncoding.EncodeToString(sum[:])
}

func upgradeWS(w http.ResponseWriter, r *http.Request) (*WSConn, error) {
	if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		return nil, errors.New("missing upgrade header")
	}
	key := strings.TrimSpace(r.Header.Get("Sec-WebSocket-Key"))
	if key == "" {
		return nil, errors.New("missing websocket key")
	}
	hijacker, ok := w.(http.Hijacker)
	if !ok {
		return nil, errors.New("hijack unsupported")
	}
	conn, rw, err := hijacker.Hijack()
	if err != nil {
		return nil, err
	}
	accept := wsAcceptKey(key)
	resp := "HTTP/1.1 101 Switching Protocols\r\n" +
		"Upgrade: websocket\r\n" +
		"Connection: Upgrade\r\n" +
		"Sec-WebSocket-Accept: " + accept + "\r\n\r\n"
	if _, err := rw.WriteString(resp); err != nil {
		_ = conn.Close()
		return nil, err
	}
	if err := rw.Flush(); err != nil {
		_ = conn.Close()
		return nil, err
	}
	if tc, ok := conn.(*net.TCPConn); ok {
		_ = tc.SetNoDelay(true)
	}
	return &WSConn{conn: conn, br: rw.Reader}, nil
}

func (c *WSConn) ReadMessage() (byte, []byte, error) {
	var msgOpcode byte
	var buf []byte
	for {
		var hdr [2]byte
		if _, err := io.ReadFull(c.br, hdr[:]); err != nil {
			return 0, nil, err
		}
		fin := (hdr[0] & 0x80) != 0
		opcode := hdr[0] & 0x0F
		masked := (hdr[1] & 0x80) != 0
		length := int64(hdr[1] & 0x7F)
		switch length {
		case 126:
			var ext [2]byte
			if _, err := io.ReadFull(c.br, ext[:]); err != nil {
				return 0, nil, err
			}
			length = int64(binary.BigEndian.Uint16(ext[:]))
		case 127:
			var ext [8]byte
			if _, err := io.ReadFull(c.br, ext[:]); err != nil {
				return 0, nil, err
			}
			val := binary.BigEndian.Uint64(ext[:])
			if val > wsMaxMsg {
				return 0, nil, errors.New("frame too large")
			}
			length = int64(val)
		}
		if length > wsMaxMsg || int64(len(buf))+length > wsMaxMsg {
			return 0, nil, errors.New("message too large")
		}
		var mask [4]byte
		if masked {
			if _, err := io.ReadFull(c.br, mask[:]); err != nil {
				return 0, nil, err
			}
		}
		payload := make([]byte, length)
		if length > 0 {
			if _, err := io.ReadFull(c.br, payload); err != nil {
				return 0, nil, err
			}
			if masked {
				for i := range payload {
					payload[i] ^= mask[i&3]
				}
			}
		}
		if opcode == wsPing {
			_ = c.WriteFrame(wsPong, payload)
			continue
		}
		if opcode == wsPong {
			continue
		}
		if opcode == wsClose {
			_ = c.WriteFrame(wsClose, nil)
			return wsClose, payload, io.EOF
		}
		if opcode != 0 {
			msgOpcode = opcode
			buf = payload
		} else {
			buf = append(buf, payload...)
		}
		if fin {
			return msgOpcode, buf, nil
		}
	}
}

func (c *WSConn) WriteText(data []byte) error {
	return c.WriteFrame(wsText, data)
}

func (c *WSConn) WriteBinary(data []byte) error {
	return c.WriteFrame(wsBinary, data)
}

func (c *WSConn) WriteFrame(opcode byte, payload []byte) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	c.cmu.Lock()
	if c.dead {
		c.cmu.Unlock()
		return net.ErrClosed
	}
	c.cmu.Unlock()
	_ = c.conn.SetWriteDeadline(time.Now().Add(8 * time.Second))
	var hdr [10]byte
	hdr[0] = 0x80 | (opcode & 0x0F)
	n := 2
	l := len(payload)
	if l <= 125 {
		hdr[1] = byte(l)
	} else if l <= 65535 {
		hdr[1] = 126
		binary.BigEndian.PutUint16(hdr[2:4], uint16(l))
		n = 4
	} else {
		hdr[1] = 127
		binary.BigEndian.PutUint64(hdr[2:10], uint64(l))
		n = 10
	}
	frame := make([]byte, n+l)
	copy(frame, hdr[:n])
	if l > 0 {
		copy(frame[n:], payload)
	}
	if _, err := c.conn.Write(frame); err != nil {
		return err
	}
	return nil
}

func (c *WSConn) Close() {
	c.cmu.Lock()
	if c.dead {
		c.cmu.Unlock()
		return
	}
	c.dead = true
	c.cmu.Unlock()
	_ = c.conn.Close()
}
