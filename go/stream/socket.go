package stream

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"

	oneshot "github.com/pepegunlab/1shot/go"
)

// socket is just enough of a WebSocket (RFC 6455) for text messages both ways. The opening, with proxies and TLS, is net/http's.
type socket struct {
	conn io.ReadWriteCloser
	in   *bufio.Reader

	mu sync.Mutex // one frame after another
}

const (
	opMore  = 0
	opText  = 1
	opClose = 8
	opPing  = 9
	opPong  = 10

	mostBytes = 4 << 20
)

// open asks the service for its stream. ctx is for the opening alone.
func open(ctx context.Context, shot *oneshot.Client) (*socket, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	key := base64.StdEncoding.EncodeToString(b)
	res, err := shot.OpenStream(ctx, http.Header{"Connection": {"Upgrade"}, "Upgrade": {"websocket"}, "Sec-Websocket-Version": {"13"}, "Sec-Websocket-Key": {key}})
	if err != nil {
		return nil, err
	}
	want := sha1.Sum([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	conn, ok := res.Body.(io.ReadWriteCloser)
	if !ok || res.StatusCode != http.StatusSwitchingProtocols || res.Header.Get("Sec-WebSocket-Accept") != base64.StdEncoding.EncodeToString(want[:]) {
		res.Body.Close()
		return nil, fmt.Errorf("no stream: %s", res.Status)
	}
	return &socket{conn: conn, in: bufio.NewReader(conn)}, nil
}

var errOver = errors.New("the stream is closed")

// read gives the next text message. Pings are answered on the way.
func (s *socket) read() ([]byte, error) {
	var message []byte
	for {
		var head [8]byte
		if _, err := io.ReadFull(s.in, head[:2]); err != nil {
			return nil, err
		}
		op, last, n := head[0]&15, head[0]&0x80 != 0, uint64(head[1]&0x7f)
		if head[0]&0x70 != 0 || head[1]&0x80 != 0 || op >= opClose && (n > 125 || !last) {
			return nil, errors.New("a frame of another form")
		}
		if n > 125 {
			size := 2
			if n == 127 {
				size = 8
			}
			if _, err := io.ReadFull(s.in, head[8-size:]); err != nil {
				return nil, err
			}
			if n = binary.BigEndian.Uint64(head[:]); size == 2 {
				n &= 0xffff
			}
		}
		if n+uint64(len(message)) > mostBytes {
			return nil, errors.New("a message that is too long")
		}
		data := make([]byte, n)
		if _, err := io.ReadFull(s.in, data); err != nil {
			return nil, err
		}
		switch op {
		case opText, opMore:
			if message = append(message, data...); last {
				return message, nil
			}
		case opPing:
			if err := s.write(opPong, data); err != nil {
				return nil, err
			}
		case opClose:
			return nil, errOver
		case opPong:
		default:
			return nil, errors.New("a frame of another form")
		}
	}
}

// write sends one frame. A client's are masked: that is the protocol's own rule, not a secret.
func (s *socket) write(op byte, data []byte) error {
	b := []byte{0x80 | op}
	switch n := len(data); {
	case n < 126:
		b = append(b, 0x80|byte(n))
	case n < 1<<16:
		b = binary.BigEndian.AppendUint16(append(b, 0x80|126), uint16(n))
	default:
		b = binary.BigEndian.AppendUint64(append(b, 0x80|127), uint64(n))
	}
	var mask [4]byte
	if _, err := rand.Read(mask[:]); err != nil {
		return err
	}
	b = append(b, mask[:]...)
	for i, x := range data {
		b = append(b, x^mask[i%4])
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.conn.Write(b)
	return err
}

// close says good-bye and hangs up.
func (s *socket) close() {
	_ = s.write(opClose, []byte{1000 >> 8, 1000 & 0xff})
	_ = s.conn.Close()
}
